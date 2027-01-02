"""Jasette's isolated WebRTC window. Private pipes only, no external page."""
import importlib.util
import json
import os
from pathlib import Path
import queue
import sys
import subprocess
import threading

if not importlib.util.find_spec("PyQt6"):
    base = Path.home() / ".local/lib/jasette/qt-dots/usr/lib"
    if (base / "python3/dist-packages/PyQt6").is_dir() and not os.getenv("JASETTE_CALL_QT"):
        env = dict(os.environ, JASETTE_CALL_QT="1", PYTHONPATH=str(base / "python3/dist-packages"),
                   LD_LIBRARY_PATH=str(base / "x86_64-linux-gnu"))
        os.execve(sys.executable, [sys.executable, "-c", sys.argv[1], sys.argv[1]], env)

from PyQt6.QtCore import QTimer, QUrl
from PyQt6.QtWebEngineCore import QWebEnginePage, QWebEngineSettings
from PyQt6.QtWebEngineWidgets import QWebEngineView
from PyQt6.QtWidgets import QApplication

origin = QUrl("https://appel.jasette.invalid/")
app = QApplication(["Jasette"])
view = QWebEngineView()
view.resize(560, 660)
view.setWindowTitle("Jasette")
initial = json.loads(sys.stdin.readline())
inbox = queue.Queue()
ready = False
busy = False

class LocalPage(QWebEnginePage):
    def acceptNavigationRequest(self, url, kind, main):
        return main and url.scheme() == "data" and not ready

    def javaScriptConsoleMessage(self, *args):
        pass

page = LocalPage(view)
view.setPage(page)
page.settings().setAttribute(QWebEngineSettings.WebAttribute.PlaybackRequiresUserGesture, False)
page.settings().setAttribute(QWebEngineSettings.WebAttribute.JavascriptCanOpenWindows, False)

def permission(req):
    types = req.PermissionType
    allowed = [types.MediaAudioCapture]
    if initial["video"]:
        allowed.extend([types.MediaAudioVideoCapture, types.MediaVideoCapture])
    if ready and req.origin().host() == origin.host() and req.permissionType() in allowed:
        req.grant()
    else:
        req.deny()

page.permissionRequested.connect(permission)

def listen():
    for line in sys.stdin:
        inbox.put(json.loads(line))
    inbox.put(None)

def loaded(ok):
    global ready
    if not ok:
        app.exit(2)
        return
    ready = True
    page.runJavaScript("receive(" + json.dumps(initial["init"]) + ")")

# Media frames never cross the desktop bridge. They travel only between
# the local window and its own native engine.
service = initial["init"].get("nativeService")
engine = None
authorized = False
remote = queue.Queue(maxsize=1)
writer = queue.Queue(maxsize=100)
closing = False


def engine_read(proc):
    try:
        for line in proc.stdout:
            message = json.loads(line)
            action = message.get("action")
            if action == "pixels":
                if not remote.full():
                    remote.put_nowait(message)
            elif action == "native":
                print(line.rstrip(), flush=True)
            elif action == "connected":
                inbox.put(message)
    finally:
        inbox.put({"action":"engine_end"})


def engine_write(proc):
    while True:
        msg = writer.get()
        if msg is None:
            proc.stdin.close()
            return
        proc.stdin.write(json.dumps(msg, separators=(',', ':')) + '\n')
        proc.stdin.flush()


def native_data(data):
    global engine
    if not service or not authorized or closing:
        return
    op = data.get("op")
    if op not in ("init", "signal", "connect", "exchange"):
        return
    if op == "init":
        if engine is not None or bool(data["body"].get("video")) != initial["video"]:
            return
        root = Path(initial["native_root"])
        argv = ([str(root/"python"), str(root/"telegram.py")] if service=="telegram"
                else [str(root/"node"), str(root/"signal.cjs")])
        engine = subprocess.Popen(argv, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                  stderr=subprocess.DEVNULL, text=True, cwd=root)
        threading.Thread(target=engine_read,args=(engine,),daemon=True).start()
        threading.Thread(target=engine_write,args=(engine,),daemon=True).start()
    if engine:
        writer.put_nowait(data)


def commands(messages):
    global busy, authorized, closing
    busy = False
    for line in messages or []:
        msg = json.loads(line)
        action = msg.get("action")
        if action == "close":
            app.quit()
            return
        if action == "local":
            if engine and authorized and not closing and not writer.full() and msg.get("op") in ("pixels","camera","mute"):
                writer.put_nowait(msg)
            continue
        if action in ("accept","start"):
            authorized = True
        if action in ("hangup","reject"):
            closing = True
            stop_engine()
        print(line, flush=True)


def stop_engine():
    global engine
    if not engine:
        return
    proc, engine = engine, None
    def reap():
        try:
            writer.put({"op":"close"},timeout=.15)
            writer.put(None,timeout=.15)
            proc.wait(timeout=1.5)
        except (queue.Full,subprocess.TimeoutExpired):
            proc.kill()
            proc.wait()
    threading.Thread(target=reap,daemon=False).start()


def poll():
    global busy, closing
    if not ready or busy:
        return
    while not inbox.empty():
        data = inbox.get()
        if data is None:
            app.quit()
            return
        action = data.get("action")
        if action == "native":
            try:
                native_data(data["native_data"])
            except (OSError, KeyError, TypeError, queue.Full):
                inbox.put({"action":"engine_end"})
            continue
        if action == "engine_end":
            if closing:
                continue
            print(json.dumps({"action":"hangup"}),flush=True)
            data = {"action":"failed","reason":"network"}
        if data["action"] in ("end","taken","failed"):
            closing = True
            stop_engine()
        page.runJavaScript("receive(" + json.dumps(data) + ")")
    if not closing and not remote.empty():
        page.runJavaScript("receive(" + json.dumps(remote.get_nowait()) + ")")
    busy = True
    page.runJavaScript("queue.splice(0)", commands)

app.aboutToQuit.connect(stop_engine)
page.loadFinished.connect(loaded)
page.setHtml(initial["html"], origin)
threading.Thread(target=listen, daemon=True).start()
timer = QTimer()
timer.timeout.connect(poll)
timer.start(60)
view.show()
sys.exit(app.exec())
