use std::collections::HashMap;
use std::sync::Arc;

use cpal::traits::{DeviceTrait, HostTrait, StreamTrait};
use cpal::{
    FromSample, InputCallbackInfo, OutputCallbackInfo, Sample, SampleFormat, SizedSample, Stream,
    StreamConfig, SupportedStreamConfig, SupportedStreamConfigRange,
};
use nnnoiseless::DenoiseState;
use opus::{Application, Channels, Decoder, Encoder};
use tokio::sync::{mpsc, watch};
use uuid::Uuid;

use crate::error::{ClientError, Result};
use crate::model::VoiceInfo;
use crate::voice::VoiceSession;
use crate::voice_proto::{Packet, HEADER_SIZE, MAX_PACKET};

const TARGET_RATE: u32 = 48_000;
const FRAME_MS: usize = 20;
const FRAME_SAMPLES: usize = (TARGET_RATE as usize * FRAME_MS) / 1000;
const DENOISE_FRAME: usize = DenoiseState::FRAME_SIZE;

#[derive(Clone, Debug)]
pub enum AudioEvent {
    Speaking(bool),
    Error(String),
}

pub struct AudioEngine {
    stop: watch::Sender<bool>,
    tasks: Vec<tokio::task::JoinHandle<()>>,
    _input: Stream,
    _output: Stream,
}

impl AudioEngine {
    pub fn start(
        session: Arc<VoiceSession>,
        voice: &VoiceInfo,
        packets: mpsc::UnboundedReceiver<Packet>,
        events: mpsc::UnboundedSender<AudioEvent>,
    ) -> Result<Self> {
        validate_voice(voice)?;
        let host = cpal::default_host();
        let input_device = host
            .default_input_device()
            .ok_or_else(|| ClientError::Audio("dispositivo de entrada ausente".into()))?;
        let output_device = host
            .default_output_device()
            .ok_or_else(|| ClientError::Audio("dispositivo de saída ausente".into()))?;

        let input_ranges = input_device
            .supported_input_configs()
            .map_err(|e| ClientError::Audio(format!("listar entradas: {e}")))?;
        let output_ranges = output_device
            .supported_output_configs()
            .map_err(|e| ClientError::Audio(format!("listar saídas: {e}")))?;
        let (input_config, input_rate) = choose_config(input_ranges)?;
        let (output_config, output_rate) = choose_config(output_ranges)?;

        let (input_tx, input_rx) = mpsc::unbounded_channel::<Vec<f32>>();
        let (output_tx, output_rx) = mpsc::unbounded_channel::<f32>();
        let (stop_tx, stop_rx) = watch::channel(false);

        let input_stream = build_input_stream(
            &input_device,
            &input_config,
            input_tx,
            input_config.channels() as usize,
        )?;
        let output_stream = build_output_stream(
            &output_device,
            &output_config,
            output_rx,
            output_config.channels() as usize,
        )?;
        input_stream
            .play()
            .map_err(|e| ClientError::Audio(format!("iniciar entrada: {e}")))?;
        output_stream
            .play()
            .map_err(|e| ClientError::Audio(format!("iniciar saída: {e}")))?;

        let capture = tokio::spawn(capture_loop(
            session.clone(),
            stop_rx.clone(),
            input_rx,
            input_rate,
            events.clone(),
        ));
        let playback = tokio::spawn(playback_loop(
            stop_rx,
            packets,
            output_tx,
            output_rate,
            session.id(),
            events,
        ));

        Ok(Self {
            stop: stop_tx,
            tasks: vec![capture, playback],
            _input: input_stream,
            _output: output_stream,
        })
    }

    pub fn stop(&self) {
        let _ = self.stop.send(true);
        for task in &self.tasks {
            task.abort();
        }
    }
}

impl Drop for AudioEngine {
    fn drop(&mut self) {
        self.stop();
    }
}

fn validate_voice(voice: &VoiceInfo) -> Result<()> {
    if voice.codec != "opus" {
        return Err(ClientError::Audio(format!(
            "codec de voz não suportado: {}",
            voice.codec
        )));
    }
    if voice.sample_rate_hz != TARGET_RATE as i32 {
        return Err(ClientError::Audio(format!(
            "taxa de voz não suportada: {} Hz",
            voice.sample_rate_hz
        )));
    }
    if voice.channels != 1 {
        return Err(ClientError::Audio(format!(
            "canais de voz não suportados: {}",
            voice.channels
        )));
    }
    if voice.frame_ms != FRAME_MS as i32 {
        return Err(ClientError::Audio(format!(
            "frame de voz não suportado: {} ms",
            voice.frame_ms
        )));
    }
    Ok(())
}

fn choose_config<I>(ranges: I) -> Result<(SupportedStreamConfig, u32)>
where
    I: Iterator<Item = SupportedStreamConfigRange>,
{
    let mut candidates: Vec<SupportedStreamConfigRange> = ranges
        .filter(|range| {
            matches!(
                range.sample_format(),
                SampleFormat::F32 | SampleFormat::I16 | SampleFormat::U16
            )
        })
        .collect();
    if candidates.is_empty() {
        return Err(ClientError::Audio(
            "nenhum dispositivo suporta F32, I16 ou U16".into(),
        ));
    }
    candidates.sort_by_key(|range| {
        let format = match range.sample_format() {
            SampleFormat::F32 => 0,
            SampleFormat::I16 => 1,
            SampleFormat::U16 => 2,
            _ => 9,
        };
        let channels = if range.channels() == 1 { 0 } else { 1 };
        let rate = preferred_rate(range);
        (
            if range.contains_rate(TARGET_RATE) {
                0
            } else {
                1
            },
            format,
            channels,
            rate.abs_diff(TARGET_RATE),
        )
    });
    let range = candidates[0];
    let rate = preferred_rate(&range);
    Ok((range.with_sample_rate(rate), rate))
}

fn preferred_rate(range: &SupportedStreamConfigRange) -> u32 {
    if range.contains_rate(TARGET_RATE) {
        TARGET_RATE
    } else if range.contains_rate(44_100) {
        44_100
    } else {
        range.max_sample_rate().clamp(8_000, 192_000)
    }
}

fn error_callback() -> impl FnMut(cpal::Error) + Send + 'static {
    |err| eprintln!("stream de áudio: {err}")
}

fn mono_from_samples<T>(data: &[T], channels: usize) -> Vec<f32>
where
    T: Copy,
    f32: FromSample<T>,
{
    let channels = channels.max(1);
    data.chunks(channels)
        .map(|frame| {
            frame
                .iter()
                .copied()
                .map(|sample| <f32 as Sample>::from_sample(sample))
                .sum::<f32>()
                / channels as f32
        })
        .collect()
}

fn input_callback<T>(
    tx: mpsc::UnboundedSender<Vec<f32>>,
    channels: usize,
) -> impl FnMut(&[T], &InputCallbackInfo) + Send + 'static
where
    T: SizedSample + Copy + 'static,
    f32: FromSample<T>,
{
    move |data, _| {
        let mono = mono_from_samples(data, channels);
        let _ = tx.send(mono);
    }
}

fn output_callback<T>(
    mut rx: mpsc::UnboundedReceiver<f32>,
    channels: usize,
) -> impl FnMut(&mut [T], &OutputCallbackInfo) + Send + 'static
where
    T: SizedSample + FromSample<f32> + 'static,
{
    move |data, _| {
        let channels = channels.max(1);
        for frame in data.chunks_mut(channels) {
            let sample = rx.try_recv().unwrap_or(0.0);
            let value = <T as Sample>::from_sample(sample);
            for output in frame {
                *output = value;
            }
        }
    }
}

fn build_input_for<T>(
    device: &cpal::Device,
    config: &StreamConfig,
    tx: mpsc::UnboundedSender<Vec<f32>>,
    channels: usize,
) -> Result<Stream>
where
    T: SizedSample + Copy + 'static,
    f32: FromSample<T>,
{
    device
        .build_input_stream::<T, _, _>(
            *config,
            input_callback::<T>(tx, channels),
            error_callback(),
            None,
        )
        .map_err(|e| ClientError::Audio(format!("criar entrada: {e}")))
}

fn build_output_for<T>(
    device: &cpal::Device,
    config: &StreamConfig,
    rx: mpsc::UnboundedReceiver<f32>,
    channels: usize,
) -> Result<Stream>
where
    T: SizedSample + FromSample<f32> + 'static,
{
    device
        .build_output_stream::<T, _, _>(
            *config,
            output_callback::<T>(rx, channels),
            error_callback(),
            None,
        )
        .map_err(|e| ClientError::Audio(format!("criar saída: {e}")))
}

fn build_input_stream(
    device: &cpal::Device,
    supported: &SupportedStreamConfig,
    tx: mpsc::UnboundedSender<Vec<f32>>,
    channels: usize,
) -> Result<Stream> {
    let config = supported.config();
    match supported.sample_format() {
        SampleFormat::F32 => build_input_for::<f32>(device, &config, tx, channels),
        SampleFormat::I16 => build_input_for::<i16>(device, &config, tx, channels),
        SampleFormat::U16 => build_input_for::<u16>(device, &config, tx, channels),
        format => Err(ClientError::Audio(format!(
            "formato de entrada não suportado: {format}"
        ))),
    }
}

fn build_output_stream(
    device: &cpal::Device,
    supported: &SupportedStreamConfig,
    rx: mpsc::UnboundedReceiver<f32>,
    channels: usize,
) -> Result<Stream> {
    let config = supported.config();
    match supported.sample_format() {
        SampleFormat::F32 => build_output_for::<f32>(device, &config, rx, channels),
        SampleFormat::I16 => build_output_for::<i16>(device, &config, rx, channels),
        SampleFormat::U16 => build_output_for::<u16>(device, &config, rx, channels),
        format => Err(ClientError::Audio(format!(
            "formato de saída não suportado: {format}"
        ))),
    }
}

struct Resampler {
    ratio: f64,
    pos: f64,
    last: f32,
    initialized: bool,
}

impl Resampler {
    fn new(from: u32, to: u32) -> Self {
        Self {
            ratio: to as f64 / from as f64,
            pos: 0.0,
            last: 0.0,
            initialized: false,
        }
    }

    fn push(&mut self, sample: f32, output: &mut Vec<f32>) {
        if !self.initialized {
            self.last = sample;
            self.initialized = true;
            return;
        }
        self.pos += self.ratio;
        while self.pos >= 1.0 {
            let fraction = (self.pos - 1.0) as f32;
            output.push(self.last + (sample - self.last) * fraction);
            self.pos -= 1.0;
        }
        self.last = sample;
    }
}

fn denoise_frame(
    state: &mut DenoiseState<'static>,
    frame: &[f32],
    first: &mut bool,
) -> (Vec<f32>, f32) {
    let mut output = Vec::with_capacity(frame.len());
    let mut denoised = [0.0f32; DENOISE_FRAME];
    let mut vad: f32 = 0.0;
    for chunk in frame.as_chunks::<DENOISE_FRAME>().0 {
        let input: Vec<f32> = chunk
            .iter()
            .map(|sample| (sample * i16::MAX as f32).clamp(i16::MIN as f32, i16::MAX as f32))
            .collect();
        vad = vad.max(state.process_frame(&mut denoised, &input));
        if *first {
            *first = false;
            continue;
        }
        output.extend(denoised.iter().map(|sample| *sample / i16::MAX as f32));
    }
    (output, vad)
}

fn speaking_from_energy(frame: &[f32]) -> bool {
    if frame.is_empty() {
        return false;
    }
    let energy = frame.iter().map(|sample| sample * sample).sum::<f32>() / frame.len() as f32;
    energy > 0.0004
}

async fn capture_loop(
    session: Arc<VoiceSession>,
    mut stop: watch::Receiver<bool>,
    mut samples: mpsc::UnboundedReceiver<Vec<f32>>,
    input_rate: u32,
    events: mpsc::UnboundedSender<AudioEvent>,
) {
    let mut encoder = match Encoder::new(TARGET_RATE, Channels::Mono, Application::Voip) {
        Ok(encoder) => encoder,
        Err(err) => {
            let _ = events.send(AudioEvent::Error(format!("codificador Opus: {err}")));
            return;
        }
    };
    let mut denoiser = DenoiseState::new();
    let mut resampler = Resampler::new(input_rate, TARGET_RATE);
    let mut frame = Vec::with_capacity(FRAME_SAMPLES);
    let mut first_denoise = true;

    loop {
        tokio::select! {
            _ = stop.changed() => break,
            received = samples.recv() => {
                let Some(samples) = received else { break };
                let mut resampled = Vec::new();
                for sample in samples {
                    resampler.push(sample, &mut resampled);
                }
                frame.extend(resampled);
                while frame.len() >= FRAME_SAMPLES {
                    let chunk: Vec<f32> = frame.drain(..FRAME_SAMPLES).collect();
                    let noise_suppression = session.noise_suppression();
                    let raw_speaking = speaking_from_energy(&chunk);
                    let (processed, vad) = if noise_suppression {
                        denoise_frame(&mut denoiser, &chunk, &mut first_denoise)
                    } else {
                        (chunk, 0.0)
                    };
                    let speaking = if noise_suppression {
                        vad > 0.5
                    } else {
                        raw_speaking
                    };
                    let _ = events.send(AudioEvent::Speaking(speaking));
                    if session.muted() || session.is_closed() {
                        continue;
                    }
                    let mut payload = vec![0u8; MAX_PACKET - HEADER_SIZE];
                    match encoder.encode_float(&processed, &mut payload) {
                        Ok(len) => {
                            if session.send_audio(payload[..len].to_vec()).await.is_err() {
                                let _ = events.send(AudioEvent::Error(
                                    "falha ao enviar áudio de voz".into(),
                                ));
                                return;
                            }
                        }
                        Err(err) => {
                            let _ = events.send(AudioEvent::Error(format!("codificar Opus: {err}")));
                            return;
                        }
                    }
                }
            }
        }
    }
}

async fn playback_loop(
    mut stop: watch::Receiver<bool>,
    mut packets: mpsc::UnboundedReceiver<Packet>,
    output: mpsc::UnboundedSender<f32>,
    output_rate: u32,
    self_id: Uuid,
    events: mpsc::UnboundedSender<AudioEvent>,
) {
    let mut decoders: HashMap<Uuid, Decoder> = HashMap::new();
    let mut resamplers: HashMap<Uuid, Resampler> = HashMap::new();
    let mut frame = vec![0.0f32; FRAME_SAMPLES];

    loop {
        tokio::select! {
            _ = stop.changed() => break,
            received = packets.recv() => {
                let Some(packet) = received else { break };
                if packet.sender_id == self_id {
                    continue;
                }
                if let std::collections::hash_map::Entry::Vacant(e) =
                    decoders.entry(packet.sender_id)
                {
                    match Decoder::new(TARGET_RATE, Channels::Mono) {
                        Ok(decoder) => {
                            e.insert(decoder);
                            resamplers.insert(
                                packet.sender_id,
                                Resampler::new(TARGET_RATE, output_rate),
                            );
                        }
                        Err(err) => {
                            let _ = events
                                .send(AudioEvent::Error(format!("decodificador Opus: {err}")));
                            continue;
                        }
                    }
                }
                let decoder = decoders.get_mut(&packet.sender_id).unwrap();
                if decoder.decode_float(&packet.payload, &mut frame, false).is_err() {
                    continue;
                }
                let resampler = resamplers.get_mut(&packet.sender_id).unwrap();
                let mut resampled = Vec::new();
                for sample in &frame {
                    resampler.push(*sample, &mut resampled);
                }
                for sample in resampled {
                    if output.send(sample).is_err() {
                        return;
                    }
                }
            }
        }
    }
}
