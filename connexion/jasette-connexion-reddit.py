#!/usr/bin/env python3
"""Jasette — the Reddit login window.

Opens https://www.reddit.com/login/. The user logs in there themselves
(captcha and two-factor authentication included). Once logged in (the
reddit_session cookie exists on reddit.com), the window opens the chat page
(https://www.reddit.com/chat/) so that Reddit also sets its chat
cookies, then writes a single JSON line on its standard output:

    {"cookies": {"reddit_session": "...", "csrf_token": "...",
                 "token_v2": "...", "loid": "...", ...},
     "platform": "reddit"}

and closes. Jasette passes it to the jasette-reddit bridge:
    {"cmd":"login","cookies":<cookies>,"platform":"reddit"}

The bridge gets the chat token from it (POST /svc/shreddit/token) and only keeps
the useful cookies, in <data>/reddit/session.json (0600).

Exit code: 0 if the cookies were written, 1 if the window was
closed before (nothing is written on standard output).

The browsing data stays in ~/.local/share/jasette/connexion-reddit
(Reddit remembers you next time). Nothing else is read.
"""
import json
import os
import re
import sys
from pathlib import Path

import gi
gi.require_version("Gtk", "4.0")
gi.require_version("WebKit", "6.0")
from gi.repository import GLib, Gtk, WebKit  # noqa: E402


# WebKitGTK has no passkeys (WebAuthn): a site that asks for one spins
# forever. Hiding WebAuthn makes Facebook, Google, X... offer another way
# (code, app, approval from a device) right away.
SANS_PASSKEY_JS = r"""(function () { try {
  var refus = function () { return Promise.reject(new DOMException("Passkeys unavailable", "NotAllowedError")); };
  var c = navigator.credentials;
  if (c) {
    var get = c.get && c.get.bind(c), create = c.create && c.create.bind(c);
    c.get = function (o) { return o && o.publicKey ? refus() : get(o); };
    c.create = function (o) { return o && o.publicKey ? refus() : create(o); };
  }
  try { delete window.PublicKeyCredential; } catch (e) {}
  Object.defineProperty(window, "PublicKeyCredential", { value: undefined, configurable: true, writable: true });
} catch (e) {} })();"""


def sans_passkey(vue):
    """Injects SANS_PASSKEY_JS in every frame, before the page's scripts."""
    vue.get_user_content_manager().add_script(WebKit.UserScript.new(
        SANS_PASSKEY_JS,
        WebKit.UserContentInjectedFrames.ALL_FRAMES,
        WebKit.UserScriptInjectionTime.START,
        None, None))

DEBUT = "https://www.reddit.com/login/"
CHAT = "https://www.reddit.com/chat/"
DOMAINES = ["https://www.reddit.com/", "https://reddit.com/", "https://chat.reddit.com/"]
# Without it, Reddit does not recognize the session.
REQUIS = {"reddit_session"}
# The ones we pass on to the bridge (the same as pont-reddit/jeton.go).
VOULUS = REQUIS | {"csrf_token", "token_v2", "loid", "session_tracker", "edgebucket", "rdt", "csv"}

DONNEES = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local" / "share") / "jasette" / "connexion-reddit"


def est_reddit(uri):
    return any(uri.startswith(p) for p in (
        "https://www.reddit.com/", "https://reddit.com/", "https://old.reddit.com/",
        "https://new.reddit.com/", "https://chat.reddit.com/", "https://sh.reddit.com/"))


class Connexion(Gtk.ApplicationWindow):
    def __init__(self, app):
        super().__init__(application=app, title="Connexion à Reddit — Jasette")
        self.set_default_size(520, 760)
        if os.environ.get("JASETTE_META_EPHEMERE") == "1":
            session = WebKit.NetworkSession.new_ephemeral()
            cookies = session.get_cookie_manager()
        else:
            DONNEES.mkdir(parents=True, exist_ok=True, mode=0o700)
            os.chmod(DONNEES, 0o700)
            session = WebKit.NetworkSession.new(str(DONNEES / "donnees"), str(DONNEES / "cache"))
            cookies = session.get_cookie_manager()
            cookies.set_persistent_storage(str(DONNEES / "cookies.sqlite"), WebKit.CookiePersistentStorage.SQLITE)
        cookies.set_accept_policy(WebKit.CookieAcceptPolicy.ALWAYS)
        self.cookies = cookies
        self.fini = False
        self.lecture = False
        self.chat_ouvert = False
        self.chat_pret = False  # the chat page has finished loading (and been read)
        self.version = None  # X-Reddit-Client-Version, read from the chat page

        self.vue = WebKit.WebView(network_session=session)

        sans_passkey(self.vue)
        reglages = self.vue.get_settings()
        # WebKit's own user agent (like the X window): an engine claiming to be
        # Chrome gets spotted. JASETTE_REDDIT_AGENT to try something else.
        if os.environ.get("JASETTE_REDDIT_AGENT"):
            reglages.set_user_agent(os.environ["JASETTE_REDDIT_AGENT"])
        reglages.set_enable_developer_extras(False)
        self.vue.connect("load-changed", self.charge)
        # « Continuer avec Google / Apple » (Continue with Google / Apple): a popup window.
        self.vue.connect("create", self.surgissante)
        # Reddit is a single-page app: we also check when the URL changes.
        self.vue.connect("notify::uri", lambda v, _p: self.verifier())
        self.set_child(self.vue)
        self.connect("close-request", self.fermee)
        # The cookies sometimes arrive after the last URL change.
        GLib.timeout_add_seconds(2, self.minuterie)
        self.vue.load_uri(DEBUT)

    def surgissante(self, vue, _action):
        """A popup window (Google or Apple login), tied to the main view."""
        reglages = WebKit.Settings()
        # Google refuses « embedded » browsers that claim to be Chrome.
        reglages.set_user_agent("Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")
        nouvelle = WebKit.WebView(related_view=vue, settings=reglages)
        fen = Gtk.Window(title="Connexion — Jasette", transient_for=self)
        fen.set_default_size(500, 680)
        fen.set_child(nouvelle)
        nouvelle.connect("ready-to-show", lambda _v: fen.present())
        nouvelle.connect("close", lambda _v: fen.destroy())
        return nouvelle

    def fermee(self, _fen):
        if not self.fini:
            print("jasette-connexion-reddit : fenêtre fermée sans connexion", file=sys.stderr)
            self.get_application().quit()
        return False

    def minuterie(self):
        if self.fini:
            return False
        self.verifier()
        return True

    def charge(self, _vue, evenement):
        if evenement == WebKit.LoadEvent.FINISHED:
            if self.chat_ouvert:
                self.lire_version()
            self.verifier()

    def lire_version(self):
        """The web client's version (X-Reddit-Client-Version header), if the
        chat page names it: the bridge reuses it as is."""
        def fini(vue, res):
            self.chat_pret = True
            try:
                val = vue.evaluate_javascript_finish(res)
                texte = val.to_string() if val is not None else ""
            except GLib.Error:
                self.verifier()
                return
            m = re.search(r'"?(?:client[-_]?version|clientVersion)"?\s*[:=]\s*"(\d{4}-\d{2}-\d{2}T[^"]{1,40})"', texte or "")
            if m:
                self.version = m.group(1)
            self.verifier()
        self.vue.evaluate_javascript("document.documentElement.outerHTML.slice(0, 400000)", -1, None, None, None, fini)

    def verifier(self):
        if self.fini or self.lecture:
            return
        uri = self.vue.get_uri() or ""
        if not est_reddit(uri):
            return
        self.lire_cookies()

    def lire_cookies(self):
        self.lecture = True
        trouves = {}
        restants = list(DOMAINES)

        def suivant():
            if not restants:
                self.lecture = False
                self.connecte(trouves)
                return
            self.cookies.get_cookies(restants.pop(0), None, recu)

        def recu(mgr, res):
            try:
                for ck in mgr.get_cookies_finish(res):
                    nom = ck.get_name()
                    if nom in VOULUS and nom not in trouves and ck.get_value():
                        trouves[nom] = ck.get_value()
            except GLib.Error as e:
                print(f"jasette-connexion-reddit : {e.message}", file=sys.stderr)
            suivant()

        suivant()

    def connecte(self, trouves):
        if self.fini or not REQUIS.issubset(trouves):
            # Not logged in yet: the timer checks again.
            return
        uri = self.vue.get_uri() or ""
        if not self.chat_ouvert:
            # Logged in: the chat page sets up-to-date csrf_token and token_v2.
            self.chat_ouvert = True
            if not uri.startswith(CHAT):
                self.vue.load_uri(CHAT)
            else:
                self.lire_version()
            return
        if not self.chat_pret or ("csrf_token" not in trouves and "token_v2" not in trouves):
            return
        self.fini = True
        if self.version:
            trouves["jasette_client_version"] = self.version
        print(json.dumps({"cookies": trouves, "platform": "reddit"}), flush=True)
        self.get_application().quit()


def main():
    app = Gtk.Application(application_id="ca.jasette.ConnexionReddit")
    etat = {"fen": None}

    def active(a):
        etat["fen"] = Connexion(a)
        etat["fen"].present()

    app.connect("activate", active)
    app.run([sys.argv[0]])
    sys.exit(0 if etat["fen"] is not None and etat["fen"].fini else 1)


if __name__ == "__main__":
    main()
