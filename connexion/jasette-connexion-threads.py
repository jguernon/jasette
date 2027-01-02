#!/usr/bin/env python3
"""Jasette — the Threads login window.

Opens https://www.threads.com/login. The user logs in there themselves,
with their Instagram account (codes, verification and two-factor
authentication included). Once logged in (the sessionid, csrftoken and
ds_user_id cookies exist on threads.com, outside the login and
verification pages), the window writes a single JSON line on its standard
output:

    {"cookies": {"sessionid": "...", "csrftoken": "...", "ds_user_id": "...",
                 "mid": "...", ..., "jasette_user_agent": "Mozilla/5.0 ..."},
     "platform": "threads"}

and closes. Jasette passes it to the jasette-threads bridge:
    {"cmd":"login","cookies":<cookies>,"platform":"threads"}

`jasette_user_agent` is not a cookie: it is this window's user agent, which the
bridge reuses to look like the same browser session. The bridge keeps
the cookies in <data>/threads/session.json (0600).

Only the threads.com cookies are read, never instagram.com's, even when
the login goes through Instagram's page. The browsing data has its own
folder, ~/.local/share/jasette/connexion-threads: nothing is shared with
the Instagram and Messenger window (connexion-meta).

Exit code: 0 if the cookies were written, 1 if the window was
closed before (nothing is written on standard output).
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

DEBUT = "https://www.threads.com/login"
DOMAINES = ["https://www.threads.com/"]
# Without them, Threads does not recognize the session (sessionid: the session;
# csrftoken: the CSRF token; ds_user_id: the account).
REQUIS = {"sessionid", "csrftoken", "ds_user_id"}
# The pages where the login is not finished.
EN_COURS = ("/login", "/challenge", "/checkpoint", "/accounts", "/auth_platform", "/consent", "/oauth", "/signup", "/two_factor")
NOM_VALIDE = re.compile(r"^[A-Za-z0-9_.\-]{1,64}$")

DONNEES = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local" / "share") / "jasette" / "connexion-threads"


def connexion_finie(uri):
    m = re.match(r"^https://(?:www\.)?threads\.com(/[^?#]*)?(?:[?#]|$)", uri)
    if not m:
        return False
    chemin = m.group(1) or "/"
    return not any(chemin == p or chemin.startswith(p + "/") for p in EN_COURS)


class Connexion(Gtk.ApplicationWindow):
    def __init__(self, app):
        super().__init__(application=app, title="Connexion à Threads — Jasette")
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
        self.agent = None

        self.vue = WebKit.WebView(network_session=session)

        sans_passkey(self.vue)
        reglages = self.vue.get_settings()
        # WebKit's own user agent: an engine claiming to be Chrome gets
        # spotted. JASETTE_THREADS_AGENT to try something else.
        if os.environ.get("JASETTE_THREADS_AGENT"):
            reglages.set_user_agent(os.environ["JASETTE_THREADS_AGENT"])
        reglages.set_enable_developer_extras(False)
        self.vue.connect("load-changed", self.charge)
        # « Continuer avec Instagram » (Continue with Instagram): sometimes a popup window.
        self.vue.connect("create", self.surgissante)
        self.vue.connect("notify::uri", lambda v, _p: self.verifier())
        self.set_child(self.vue)
        self.connect("close-request", self.fermee)
        # The cookies sometimes arrive after the last URL change.
        GLib.timeout_add_seconds(2, self.minuterie)
        self.vue.load_uri(DEBUT)

    def surgissante(self, vue, _action):
        """A popup window (Instagram login), tied to the main view: the same
        browser, with the same user agent."""
        reglages = WebKit.Settings()
        if os.environ.get("JASETTE_THREADS_AGENT"):
            reglages.set_user_agent(os.environ["JASETTE_THREADS_AGENT"])
        nouvelle = WebKit.WebView(related_view=vue, settings=reglages)
        fen = Gtk.Window(title="Connexion — Jasette", transient_for=self)
        fen.set_default_size(500, 680)
        fen.set_child(nouvelle)
        nouvelle.connect("ready-to-show", lambda _v: fen.present())
        nouvelle.connect("close", lambda _v: fen.destroy())
        return nouvelle

    def fermee(self, _fen):
        if not self.fini:
            print("jasette-connexion-threads : fenêtre fermée sans connexion", file=sys.stderr)
            self.get_application().quit()
        return False

    def minuterie(self):
        if self.fini:
            return False
        self.verifier()
        return True

    def charge(self, _vue, evenement):
        if evenement == WebKit.LoadEvent.FINISHED:
            if self.agent is None:
                self.lire_agent()
            self.verifier()

    def lire_agent(self):
        """This window's browser user agent (the bridge reuses it)."""
        def fini(vue, res):
            try:
                val = vue.evaluate_javascript_finish(res)
                texte = val.to_string() if val is not None else ""
            except GLib.Error:
                return
            if texte and texte.startswith("Mozilla/"):
                self.agent = texte[:400]
                self.verifier()
        self.vue.evaluate_javascript("navigator.userAgent", -1, None, None, None, fini)

    def verifier(self):
        if self.fini or self.lecture:
            return
        if not connexion_finie(self.vue.get_uri() or ""):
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
                    if NOM_VALIDE.match(nom) and nom not in trouves and ck.get_value():
                        trouves[nom] = ck.get_value()
            except GLib.Error as e:
                print(f"jasette-connexion-threads : {e.message}", file=sys.stderr)
            suivant()

        suivant()

    def connecte(self, trouves):
        if self.fini or not REQUIS.issubset(trouves):
            # Not logged in yet: the timer checks again.
            return
        if not connexion_finie(self.vue.get_uri() or ""):
            return
        if self.agent is None:
            # The user agent first (one more page at most): the timer checks again.
            self.lire_agent()
            return
        self.fini = True
        trouves["jasette_user_agent"] = self.agent
        print(json.dumps({"cookies": trouves, "platform": "threads"}), flush=True)
        self.get_application().quit()


def main():
    app = Gtk.Application(application_id="ca.jasette.ConnexionThreads")
    etat = {"fen": None}

    def active(a):
        etat["fen"] = Connexion(a)
        etat["fen"].present()

    app.connect("activate", active)
    app.run([sys.argv[0]])
    sys.exit(0 if etat["fen"] is not None and etat["fen"].fini else 1)


if __name__ == "__main__":
    main()
