#!/usr/bin/env python3
import argparse
import ctypes
import json
import os
import re
import shutil
import ssl
import subprocess
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

import gi

gi.require_version("Atspi", "2.0")
from gi.repository import Atspi

ROOT = Path(__file__).resolve().parent.parent
COMPOSE = ROOT / "docker-compose.yml"
CERTS = ROOT / ".dev-certs"
OUT = ROOT / "packaging" / "out" / "e2e"
BASE = "https://localhost:8443"

x11 = ctypes.CDLL("libX11.so.6")
xtst = ctypes.CDLL("libXtst.so.6")
x11.XOpenDisplay.argtypes = [ctypes.c_char_p]
x11.XOpenDisplay.restype = ctypes.c_void_p
x11.XRaiseWindow.argtypes = [ctypes.c_void_p, ctypes.c_ulong]
x11.XFlush.argtypes = [ctypes.c_void_p]
x11.XSync.argtypes = [ctypes.c_void_p, ctypes.c_int]
x11.XDefaultScreen.argtypes = [ctypes.c_void_p]
x11.XDefaultScreen.restype = ctypes.c_int
x11.XDefaultRootWindow.argtypes = [ctypes.c_void_p]
x11.XDefaultRootWindow.restype = ctypes.c_ulong
x11.XInternAtom.argtypes = [ctypes.c_void_p, ctypes.c_char_p, ctypes.c_int]
x11.XInternAtom.restype = ctypes.c_ulong
x11.XSendEvent.argtypes = [ctypes.c_void_p, ctypes.c_ulong, ctypes.c_int, ctypes.c_ulong, ctypes.c_void_p]


class XClientMessageEvent(ctypes.Structure):
    _fields_ = [
        ("type", ctypes.c_int),
        ("serial", ctypes.c_ulong),
        ("send_event", ctypes.c_int),
        ("display", ctypes.c_void_p),
        ("window", ctypes.c_ulong),
        ("message_type", ctypes.c_ulong),
        ("format", ctypes.c_int),
        ("data", ctypes.c_long * 5),
    ]
xtst.XTestFakeMotionEvent.argtypes = [ctypes.c_void_p, ctypes.c_int, ctypes.c_int, ctypes.c_int, ctypes.c_ulong]
xtst.XTestFakeButtonEvent.argtypes = [ctypes.c_void_p, ctypes.c_uint, ctypes.c_int, ctypes.c_ulong]
x11.XGetImage.argtypes = [ctypes.c_void_p, ctypes.c_ulong, ctypes.c_int, ctypes.c_int, ctypes.c_uint, ctypes.c_uint, ctypes.c_ulong, ctypes.c_int]
x11.XGetImage.restype = ctypes.c_void_p
x11.XDestroyImage.argtypes = [ctypes.c_void_p]


class XImage(ctypes.Structure):
    _fields_ = [
        ("width", ctypes.c_int),
        ("height", ctypes.c_int),
        ("xoffset", ctypes.c_int),
        ("format", ctypes.c_int),
        ("data", ctypes.c_char_p),
        ("byte_order", ctypes.c_int),
        ("bitmap_unit", ctypes.c_int),
        ("bitmap_bit_order", ctypes.c_int),
        ("bitmap_pad", ctypes.c_int),
        ("depth", ctypes.c_int),
        ("bytes_per_line", ctypes.c_int),
        ("bits_per_pixel", ctypes.c_int),
        ("red_mask", ctypes.c_ulong),
        ("green_mask", ctypes.c_ulong),
        ("blue_mask", ctypes.c_ulong),
    ]


CTX = ssl._create_unverified_context()
DISPLAY = os.environ.get("DISPLAY", ":0")


def fail(message):
    print(f"FAIL: {message}", file=sys.stderr)
    raise SystemExit(1)


def run(cmd, env=None, check=True, capture=False):
    return subprocess.run(cmd, env=env, check=check, text=True, capture_output=capture)


def api(method, path, payload=None, token=None):
    data = json.dumps(payload).encode() if payload is not None else None
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, context=CTX, timeout=10) as resp:
            return json.loads(resp.read().decode())
    except urllib.error.HTTPError as exc:
        return {"http_error": exc.code, "body": exc.read().decode()}
    except (urllib.error.URLError, TimeoutError, ConnectionError) as exc:
        return {"network_error": str(exc)}


def wait_for(predicate, description, timeout=90, interval=0.5):
    deadline = time.time() + timeout
    last = None
    while time.time() < deadline:
        last = predicate()
        if last:
            return last
        time.sleep(interval)
    fail(f"timeout aguardando {description} (último: {last!r})")


def generate_certs():
    run(["bash", str(ROOT / "scripts" / "generate-dev-certs.sh")], capture=True)
    print("OK: certificados dev prontos")


def compose_env():
    env = os.environ.copy()
    env.update({
        "POSTGRES_PASSWORD": "sala",
        "ROOM_NAME": "sala",
        "ROOM_PASSWORD": "roompass",
        "HOST_PASSWORD": "hostpass",
        "JWT_SECRET": subprocess.check_output(["openssl", "rand", "-hex", "32"], text=True).strip(),
        "VOKKO_CERTS_DIR": str(CERTS),
    })
    return env


def start_infra(env):
    print("==> Subindo infraestrutura Docker")
    run(["docker", "compose", "-f", str(COMPOSE), "down", "-v"], env=env, check=False, capture=True)
    run(["docker", "compose", "-f", str(COMPOSE), "up", "-d", "--build"], env=env)
    wait_for(lambda: health_ok(), "saúde da API", timeout=120, interval=1)
    print("PASS: infraestrutura pronta")


def health_ok():
    try:
        return api("GET", "/healthz").get("status") == "ok"
    except Exception:
        return False


def a11y_bus():
    out = subprocess.check_output([
        "gdbus", "call", "--session", "--dest", "org.a11y.Bus",
        "--object-path", "/org/a11y/bus", "--method", "org.a11y.Bus.GetAddress",
    ], text=True).strip()
    return out.strip("(')").split(",")[0]


def ensure_binary(explicit):
    if explicit:
        binary = Path(explicit).resolve()
        if not binary.is_file():
            fail(f"binário não encontrado: {binary}")
        return binary
    binary = ROOT / "client" / "target" / "release" / "vokko-client"
    if not binary.is_file():
        print("==> Compilando cliente release")
        run(["cargo", "build", "--release", "--features", "gui voice audio", "--bin", "vokko-client"],
            env={**os.environ, "PATH": str(Path.home() / ".cargo/bin") + ":" + os.environ["PATH"]},
            cwd=str(ROOT / "client"))
    return binary


def launch_client(binary, a11y, name, pidfile, logfile, ca_cert=None):
    env = os.environ.copy()
    env.pop("WAYLAND_DISPLAY", None)
    env.update({
        "DISPLAY": DISPLAY,
        "GDK_BACKEND": "x11",
        "AT_SPI_BUS_ADDRESS": a11y,
    })
    if ca_cert:
        env["VOKKO_CA_CERT_FILE"] = str(ca_cert)
    cmd = [
        "dbus-run-session", "--", "sh", "-c",
        f'echo $$ > "{pidfile}"; exec "{binary}"',
    ]
    log = open(logfile, "wb")
    proc = subprocess.Popen(cmd, env=env, stdout=log, stderr=subprocess.STDOUT)
    pid = wait_for(
        lambda: int(pidfile.read_text().strip()) if pidfile.exists() else None,
        f"PID do cliente {name}", timeout=20, interval=0.1,
    )
    return proc, pid, log


def atspi_app(pid, timeout=30):
    def find():
        desktop = Atspi.get_desktop(0)
        for i in range(desktop.get_child_count()):
            app = desktop.get_child_at_index(i)
            if app.get_name() == "vokko-client" and app.get_process_id() == pid and app.get_child_count() > 0:
                return app
        return None

    return wait_for(find, f"janela Atspi do PID {pid}", timeout=timeout, interval=0.3)


def panel_of(app):
    return app.get_child_at_index(0).get_child_at_index(0)


def widgets(panel):
    expected = {
        2: ("text", ""),
        3: ("text", ""),
        4: ("text", ""),
        5: ("password text", ""),
        6: ("check box", "Entrar como host (usa senha do host)"),
        8: ("button", "Conectar"),
        9: ("button", "Sair"),
        10: ("label", "Pronto para conectar."),
        11: ("label", "Voz: desconectada"),
        12: ("label", "Falando: não"),
        13: ("check box", "Microfone silenciado"),
        14: ("check box", "RNNoise (supressão de ruído)"),
        15: ("label", "Participantes: nenhum"),
    }
    nodes = {}
    for idx, (role, name) in expected.items():
        node = panel.get_child_at_index(idx)
        actual = node.get_role_name()
        if actual != role or (name and node.get_name() != name):
            fail(f"layout inesperado no widget {idx}: {actual}/{node.get_name()!r}")
        nodes[idx] = node
    return nodes


def set_entry(node, value):
    node.get_editable_text_iface().set_text_contents(value)


def click_button(node):
    if not Atspi.Action.do_action(node.get_action_iface(), 0):
        fail(f"ação de clique falhou em {node.get_name()!r}")


def label(node):
    return node.get_name()


def window_geometry(pid):
    tree = subprocess.check_output(["xwininfo", "-root", "-tree"], text=True)
    candidates = [line.split()[0] for line in tree.splitlines() if '"Vokko"' in line]
    for wid in candidates:
        prop = subprocess.run(["xprop", "-id", wid, "_NET_WM_PID"], text=True, capture_output=True)
        if f"= {pid}" not in prop.stdout:
            continue
        geo = subprocess.check_output(["xwininfo", "-id", wid], text=True)
        x = int(re.search(r"Absolute upper-left X:\s+(-?\d+)", geo).group(1))
        y = int(re.search(r"Absolute upper-left Y:\s+(-?\d+)", geo).group(1))
        return int(wid, 16), x, y
    return None


def pointer_click(dpy, x, y):
    screen = x11.XDefaultScreen(dpy)
    xtst.XTestFakeMotionEvent(dpy, screen, x, y, 0)
    x11.XSync(dpy, 0)
    time.sleep(0.2)
    xtst.XTestFakeButtonEvent(dpy, 1, 1, 0)
    x11.XSync(dpy, 0)
    time.sleep(0.1)
    xtst.XTestFakeButtonEvent(dpy, 1, 0, 0)
    x11.XSync(dpy, 0)


def activate_window(dpy, wid):
    root = x11.XDefaultRootWindow(dpy)
    atom = x11.XInternAtom(dpy, b"_NET_ACTIVE_WINDOW", 0)
    if not atom:
        return
    ev = XClientMessageEvent(33, 0, 1, dpy, wid, atom, 32, (2, 0, 0, 0, 0))
    x11.XSendEvent(dpy, root, 0, ctypes.c_ulong(1 << 20), ctypes.byref(ev))
    x11.XSync(dpy, 0)
    time.sleep(0.4)


def click_checkbox(dpy, wid, win_x, win_y, node, timeout=15):
    before = Atspi.StateSet.contains(node.get_state_set(), Atspi.StateType.CHECKED)
    ext = Atspi.Component.get_extents(node.get_component_iface(), Atspi.CoordType.WINDOW)
    x = win_x + ext.x + ext.width // 2
    y = win_y + ext.y + ext.height // 2
    activate_window(dpy, wid)
    pointer_click(dpy, x, y)
    wait_for(
        lambda: Atspi.StateSet.contains(node.get_state_set(), Atspi.StateType.CHECKED) != before,
        f"alternância do checkbox {node.get_name()!r}", timeout=timeout, interval=0.2,
    )


def save_window(dpy, wid, w, h, path):
    ptr = x11.XGetImage(dpy, wid, 0, 0, w, h, 0xFFFFFFFF, 2)
    if not ptr:
        return False
    img = ctypes.cast(ptr, ctypes.POINTER(XImage)).contents
    bw, bh, bpl = img.width, img.height, img.bytes_per_line
    raw = ctypes.string_at(img.data, bpl * bh)
    x11.XDestroyImage(ptr)
    from PIL import Image
    Image.frombytes("RGB", (bw, bh), raw, "raw", "BGRX", bpl).save(path)
    return True


def fill_and_connect(name, nodes, server="localhost:8443", room="sala", password="roompass"):
    set_entry(nodes[2], server)
    set_entry(nodes[3], room)
    set_entry(nodes[4], name)
    set_entry(nodes[5], password)
    click_button(nodes[8])
    wait_for(lambda: "Aguardando aprovação" in label(nodes[10]), f"pedido pendente de {name}", timeout=30)
    print(f"PASS: {name} enviou pedido de entrada pela GUI")


def approve_requests(token, expected=2):
    def pending():
        res = api("GET", "/api/v1/room/requests", token=token)
        if "http_error" in res:
            return None
        items = res.get("requests", []) if isinstance(res, dict) else res
        return [i for i in items if i.get("status") == "pending"] or None

    requests = wait_for(lambda: pending() if len(pending() or []) >= expected else None,
                        f"{expected} pedidos pendentes", timeout=60, interval=1)
    for entry in requests[:expected]:
        rid = entry.get("id") or entry.get("join_request_id")
        res = api("POST", f"/api/v1/room/requests/{rid}/approve", token=token)
        if "http_error" in res:
            fail(f"aprovação falhou: {res}")
        print(f"PASS: aprovação REST do pedido {rid}")


def server_logs(env=None):
    out = subprocess.run(["docker", "compose", "-f", str(COMPOSE), "logs", "server"],
                         env=env, text=True, capture_output=True, check=False)
    return out.stdout + out.stderr


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", help="caminho do binário vokko-client")
    args = parser.parse_args()

    if not shutil.which("docker") or not shutil.which("openssl"):
        fail("docker e openssl são obrigatórios")
    if not os.environ.get("DBUS_SESSION_BUS_ADDRESS"):
        fail("DBUS_SESSION_BUS_ADDRESS é obrigatório")

    from PIL import Image
    dpy = x11.XOpenDisplay(DISPLAY.encode())
    if not dpy:
        fail(f"não foi possível abrir DISPLAY={DISPLAY}")

    binary = ensure_binary(args.binary)
    a11y = a11y_bus()
    generate_certs()
    env = compose_env()
    procs = []
    logs = []

    try:
        start_infra(env)
        host = api("POST", "/api/v1/auth/host", {
            "room_name": "sala",
            "host_password": "hostpass",
            "display_name": "e2e-host",
            "client_version": "0.1.0",
        })
        if "http_error" in host or not host.get("session_token"):
            fail(f"autenticação do host falhou: {host}")
        print("PASS: host autenticado via REST")

        OUT.mkdir(parents=True, exist_ok=True)
        clients = {}
        for name in ("gui1", "gui2"):
            pidfile = OUT / f"{name}.pid"
            logfile = OUT / f"{name}.log"
            pidfile.unlink(missing_ok=True)
            proc, pid, log = launch_client(binary, a11y, name, pidfile, logfile, CERTS / "dev-ca.pem")
            procs.append(proc)
            logs.append(log)
            nodes = widgets(panel_of(atspi_app(pid)))
            clients[name] = (pid, nodes)
            print(f"PASS: cliente GTK {name} iniciado (PID {pid})")

        fill_and_connect("gui1", clients["gui1"][1])
        fill_and_connect("gui2", clients["gui2"][1])
        approve_requests(host["session_token"], 2)

        for name, (pid, nodes) in clients.items():
            wait_for(lambda: label(nodes[11]) == "Voz: conectada",
                     f"voz DTLS/áudio conectada em {name}", timeout=60)
            print(f"PASS: {name} voz conectada: {label(nodes[11])}")

        for name, (pid, nodes) in clients.items():
            geo = wait_for(lambda: window_geometry(pid), f"geometria X11 de {name}", timeout=15)
            wid, wx, wy = geo
            click_checkbox(dpy, wid, wx, wy, nodes[13])
            wait_for(lambda: "silenciado" in label(nodes[10]).lower(), f"mute em {name}", timeout=10)
            print(f"PASS: {name} mute ativado: {label(nodes[10])}")
            click_checkbox(dpy, wid, wx, wy, nodes[13])
            wait_for(lambda: "ativo" in label(nodes[10]).lower(), f"unmute em {name}", timeout=10)
            print(f"PASS: {name} mute desativado: {label(nodes[10])}")
            save_window(dpy, wid, 620, 700, OUT / f"{name}.png")

        logs_text = server_logs(env)
        auth_lines = [line for line in logs_text.splitlines() if "voice autenticado" in line]
        if len(auth_lines) < 2:
            fail(f"servidor não registrou 2 sessões voice autenticadas ({len(auth_lines)})")
        print(f"PASS: servidor registrou {len(auth_lines)} sessões DTLS autenticadas")

        click_button(clients["gui2"][1][9])
        wait_for(lambda: label(clients["gui2"][1][11]) == "Voz: desconectada", "saída de gui2", timeout=20)
        wait_for(lambda: label(clients["gui2"][1][10]) == "Você saiu da sala.", "status de saída de gui2", timeout=10)
        print("PASS: gui2 saiu da sala pela GUI (voz desconectada)")

        print("PASS: E2E GUI + áudio + DTLS concluído")
    finally:
        for proc in procs:
            proc.terminate()
        for log in logs:
            log.close()
        subprocess.run(["pkill", "-x", "vokko-client"], check=False)
        subprocess.run(["docker", "compose", "-f", str(COMPOSE), "down", "-v"], env=env, check=False, capture_output=True)


if __name__ == "__main__":
    main()
