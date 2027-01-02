#!/usr/bin/env python3
"""Jasette — the GroupMe login window.

Opens https://web.groupme.com/. The user signs in there themselves (phone
code, Microsoft, Google, Apple or Facebook account included). Once signed
in, the GroupMe web app keeps the account's access token in localStorage
(« access_token »; older versions: the « token » cookie of .groupme.com).
As soon as the window sees it, it writes a single JSON line on its standard
output:

    {"cookies": {"token": "..."}, "platform": "groupme"}

and closes. Jasette passes it to the jasette-groupme bridge:
    {"cmd":"login","cookies":<cookies>,"platform":"groupme"}

Fallback: the title bar has a field where the user can paste the access
token shown on https://dev.groupme.com/ (« Access Token », top right, after
signing in there); « Utiliser » writes the same line.

The bridge keeps the token in <data>/groupme/session.json (0600).

Exit code: 0 if the token was written, 1 if the window was closed before
(nothing is written on standard output).

The browsing data stays in ~/.local/share/jasette/connexion-groupme
(GroupMe remembers you next time). Nothing else is read.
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

DEBUT = "https://web.groupme.com/"
DOMAINES = ["https://web.groupme.com/", "https://groupme.com/"]
JETON = re.compile(r"^[A-Za-z0-9_-]{20,200}$")

DONNEES = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local" / "share") / "jasette" / "connexion-groupme"

LIRE_JETON = """
(() => {
  try {
    return localStorage.getItem("access_token") || sessionStorage.getItem("access_token") || "";
  } catch (e) {
    return "";
  }
})()
"""


def est_groupme(uri):
    return re.match(r"^https://([a-z0-9-]+\.)?groupme\.com/", uri or "") is not None


def jeton_valide(t):
    return bool(t) and JETON.match(t) is not None


class Connexion(Gtk.ApplicationWindow):
    def __init__(self, app):
        super().__init__(application=app, title="Connexion à GroupMe — Jasette")
        self.set_default_size(560, 780)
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

        # Fallback: the token from dev.groupme.com, pasted by hand.
        barre = Gtk.HeaderBar()
        self.champ = Gtk.PasswordEntry()
        self.champ.set_show_peek_icon(True)
        self.champ.set_property("placeholder-text", "ou collez le jeton de dev.groupme.com")
        self.champ.set_size_request(260, -1)
        self.champ.connect("activate", lambda _c: self.coller())
        bouton = Gtk.Button(label="Utiliser")
        bouton.connect("clicked", lambda _b: self.coller())
        barre.pack_start(self.champ)
        barre.pack_start(bouton)
        self.set_titlebar(barre)

        self.vue = WebKit.WebView(network_session=session)

        sans_passkey(self.vue)
        reglages = self.vue.get_settings()
        if os.environ.get("JASETTE_GROUPME_AGENT"):
            reglages.set_user_agent(os.environ["JASETTE_GROUPME_AGENT"])
        reglages.set_enable_developer_extras(False)
        self.vue.connect("load-changed", self.charge)
        # « Se connecter avec Microsoft / Google / Apple / Facebook »: a popup window.
        self.vue.connect("create", self.surgissante)
        self.set_child(self.vue)
        self.connect("close-request", self.fermee)
        GLib.timeout_add_seconds(2, self.minuterie)
        self.vue.load_uri(DEBUT)

    def surgissante(self, vue, _action):
        """A popup window (Microsoft, Google, Apple or Facebook login)."""
        reglages = WebKit.Settings()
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
            print("jasette-connexion-groupme : fenêtre fermée sans connexion", file=sys.stderr)
            self.get_application().quit()
        return False

    def minuterie(self):
        if self.fini:
            return False
        self.verifier()
        return True

    def charge(self, _vue, evenement):
        if evenement == WebKit.LoadEvent.FINISHED:
            self.verifier()

    def verifier(self):
        if self.fini or self.lecture or not est_groupme(self.vue.get_uri() or ""):
            return
        self.lecture = True

        def fini(vue, res):
            try:
                val = vue.evaluate_javascript_finish(res)
                texte = val.to_string() if val is not None else ""
            except GLib.Error:
                texte = ""
            if jeton_valide(texte):
                self.lecture = False
                self.connecte(texte)
                return
            self.lire_cookie()

        self.vue.evaluate_javascript(LIRE_JETON, -1, None, None, None, fini)

    def lire_cookie(self):
        """The older web app's « token » cookie."""
        restants = list(DOMAINES)
        trouve = {}

        def suivant():
            if trouve.get("token") or not restants:
                self.lecture = False
                if trouve.get("token"):
                    self.connecte(trouve["token"])
                return
            self.cookies.get_cookies(restants.pop(0), None, recu)

        def recu(mgr, res):
            try:
                for ck in mgr.get_cookies_finish(res):
                    if ck.get_name() == "token" and jeton_valide(ck.get_value()):
                        trouve["token"] = ck.get_value()
            except GLib.Error as e:
                print(f"jasette-connexion-groupme : {e.message}", file=sys.stderr)
            suivant()

        suivant()

    def coller(self):
        texte = self.champ.get_text().strip().strip('"')
        if not jeton_valide(texte):
            self.champ.add_css_class("error")
            return
        self.connecte(texte)

    def connecte(self, jeton):
        if self.fini:
            return
        self.fini = True
        print(json.dumps({"cookies": {"token": jeton}, "platform": "groupme"}), flush=True)
        self.get_application().quit()


def main():
    app = Gtk.Application(application_id="ca.jasette.ConnexionGroupMe")
    etat = {"fen": None}

    def active(a):
        etat["fen"] = Connexion(a)
        etat["fen"].present()

    app.connect("activate", active)
    app.run([sys.argv[0]])
    sys.exit(0 if etat["fen"] is not None and etat["fen"].fini else 1)


if __name__ == "__main__":
    main()
