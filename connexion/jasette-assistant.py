#!/usr/bin/env python3
"""A separate browser per assistant. Official site navigation only."""
import os
import json
import re
import sys
from urllib.parse import urlsplit

# The native WebKit build may lack WebRTC. Keep login and video profiles separate.
if __name__ == "__main__" and sys.argv[1:3] == ["dots", "browser"]:
    import importlib.util
    from pathlib import Path
    qt = Path(__file__).resolve().with_name("jasette-ordinateur.py")
    base = Path.home() / ".local/lib/jasette/qt-dots/usr/lib"
    if qt.is_file() and (importlib.util.find_spec("PyQt6.QtWebEngineWidgets") if importlib.util.find_spec("PyQt6") else False):
        os.execv(sys.executable, [sys.executable, str(qt)])
    if qt.is_file() and (base / "python3/dist-packages/PyQt6").is_dir():
        env = os.environ.copy()
        env["PYTHONPATH"] = str(base / "python3/dist-packages")
        env["LD_LIBRARY_PATH"] = str(base / "x86_64-linux-gnu")
        os.execve(sys.executable, [sys.executable, str(qt)], env)

import gi
gi.require_version("Gtk", "4.0")
gi.require_version("WebKit", "6.0")
from gi.repository import Gio, GLib, Gtk, WebKit

SITES = {
    "dots": "https://chatgpt.com/dots/home",
    "grok-bot": "https://grok.com/product/bot",
    "muse": "https://muse.ai/",
    "claude": "https://claude.ai/new",
}


def navigation(view, decision, kind):
    if kind in (WebKit.PolicyDecisionType.NAVIGATION_ACTION,
                WebKit.PolicyDecisionType.NEW_WINDOW_ACTION):
        uri = decision.get_navigation_action().get_request().get_uri()
        if uri != "about:blank" and urlsplit(uri).scheme != "https":
            decision.ignore()
            return True
    return False


def window(app, view):
    win = Gtk.ApplicationWindow(application=app, title="Jasette")
    win.set_default_size(920, 840)
    box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
    win.set_child(box)
    bar = Gtk.Box(spacing=12, margin_top=8, margin_bottom=8, margin_start=10, margin_end=10)
    box.append(bar)
    back = Gtk.Button(label="Retour")
    back.connect("clicked", lambda *_: view.go_back())
    bar.append(back)
    host = Gtk.Label(hexpand=True, selectable=True)
    bar.append(host)
    view.connect("notify::uri", lambda v, _: host.set_text(urlsplit(v.get_uri() or "").hostname or ""))
    reload = Gtk.Button(label="Actualiser")
    reload.connect("clicked", lambda *_: view.reload())
    bar.append(reload)
    view.set_vexpand(True)
    box.append(view)
    view.connect("decide-policy", navigation)
    view.connect("close", lambda *_: win.close())

    def popup(parent, action):
        if not action.is_user_gesture():
            return None
        child = WebKit.WebView(related_view=parent)
        sub = window(app, child)
        sub.set_transient_for(win)
        sub.set_destroy_with_parent(True)
        child.connect("ready-to-show", lambda *_: sub.present())
        return child

    view.connect("create", popup)
    return win


# Only open a unique, visible first-party entry point. Never read inputs,
# approve a prompt, take control, or click anything in a remote frame.
with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "dots", "navigation-dots.js"),
          encoding="utf-8") as script:
    LOCATE = script.read()



def locate(win, action, site):
    view = win.main_view
    win.request += 1
    request = win.request
    info = win.info
    browser = action == "browser"
    step = 0
    view.set_opacity(0 if browser else 1)
    view.set_sensitive(not browser)
    info.set_text("Chargement…" if browser else
                  "Recherche de la demande de connexion à " + site + " dans ChatGPT Dots…")
    info.set_visible(True)

    def reveal():
        view.set_opacity(1)
        view.set_sensitive(True)
        info.set_visible(False)
        return False

    def check(attempt):
        if not win.get_visible() or request != win.request:
            return False
        if browser and (urlsplit(view.get_uri() or "").hostname not in (None, "chatgpt.com")
                        or (view.get_title() or "").startswith(("Just a moment", "Un instant"))):
            return reveal()
        if attempt >= 50:
            reveal()
            info.set_text("Dans le profil du Dot, ouvre Appareils puis Voir." if browser else
                          "Dans Dots, sélectionne la demande pour " + site + ". Vérifie le site avant de continuer.")
            return False

        def done(v, result):
            nonlocal step
            if request != win.request:
                return
            try:
                step = max(step, v.evaluate_javascript_finish(result).to_int32())
                if step == 4:
                    reveal()
                    return
            except GLib.Error:
                pass
            GLib.timeout_add(900, check, attempt + 1)

        script = "(" + LOCATE + ")(" + json.dumps(action) + "," + json.dumps(site) + "," + str(step) + ")"
        view.evaluate_javascript(script, -1, "jasette-navigation", None, None, done)
        return False

    check(0)


def start(app, invocation):
    args = invocation.get_arguments()[1:]
    if not args or args[0] not in SITES:
        return 1
    key = args[0]
    win = getattr(app, "main", None)
    if win is None or not win.get_visible():
        paths = [os.path.join(root, "jasette", "web", key)
                 for root in (GLib.get_user_data_dir(), GLib.get_user_cache_dir())]
        for path in paths:
            os.makedirs(path, mode=0o700, exist_ok=True)
        session = WebKit.NetworkSession.new(*paths)
        session.get_cookie_manager().set_persistent_storage(
            os.path.join(paths[0], "cookies.sqlite"), WebKit.CookiePersistentStorage.SQLITE)
        view = WebKit.WebView(network_session=session)
        win = app.main = window(app, view)
        win.main_view = view
        if key == "dots":
            def manual(*_):
                win.request += 1
                view.set_opacity(1)
                view.set_sensitive(True)
                win.info.set_visible(False)

            computer = Gtk.Button(label="Ordinateur du Dot")
            computer.connect("clicked", lambda *_: locate(win, "browser", ""))
            win.get_child().get_first_child().append(computer)
            show = Gtk.Button(label="Afficher ChatGPT")
            show.connect("clicked", manual)
            win.get_child().get_first_child().append(show)
            view.connect("notify::sensitive", lambda v, _: show.set_visible(not v.get_sensitive()))
            show.set_visible(False)
        win.request = 0
        win.info = Gtk.Label(wrap=True, margin_start=12, margin_end=12, margin_bottom=8)
        win.info.set_visible(False)
        box = win.get_child()
        box.insert_child_after(win.info, box.get_first_child())
        view.load_uri(SITES[key])
    win.present()
    if (key == "dots" and len(args) == 3 and args[1] in ("login", "browser")
            and (args[1] == "browser" or re.fullmatch(r"[a-z0-9.-]{1,253}", args[2]))):
        locate(win, args[1], args[2])
    return 0


if __name__ == "__main__":
    if len(sys.argv) not in (2, 4) or sys.argv[1] not in SITES:
        sys.exit(1)
    os.umask(0o077)
    app = Gtk.Application(application_id="ca.jasette.Web." + sys.argv[1],
                          flags=Gio.ApplicationFlags.HANDLES_COMMAND_LINE)
    app.connect("command-line", start)
    sys.exit(app.run(sys.argv))
