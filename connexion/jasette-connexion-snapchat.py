#!/usr/bin/env python3
"""Jasette — the Snapchat login window (EXPERIMENTAL).

Opens https://web.snapchat.com/. The user logs in there themselves
(captcha, codes and two-factor authentication included): Jasette never sees
nor keeps the password. A banner at the top recalls the risk: unofficial
client, the account can be locked; use a test account.

Once logged in (the __Host-sc-a-auth-session cookie exists on
accounts.snapchat.com and the page is back on Snapchat for Web, outside the
login pages), the window writes a single JSON line on its standard output:

    {"cookies": {"__Host-sc-a-auth-session": "...", ...,
                 "jasette_user_agent": "Mozilla/5.0 ...",
                 "jasette_cookie_hosts": "{\\"__Host-sc-a-auth-session\\": \\"accounts.snapchat.com\\", ...}"},
     "platform": "snapchat"}

and closes. Jasette passes it to the jasette-snapchat bridge, with the
user's consent to the warning:
    {"cmd":"login","accepte_risque":true,"cookies":<cookies>,"platform":"snapchat"}

`jasette_user_agent` and `jasette_cookie_hosts` are not cookies: this
window's user agent (the bridge reuses it, so Snap sees the same browser) and
the host of each cookie (snapchat.com hosts only).

User agent. Snap refuses Firefox. WebKitGTK's own user agent looks like
Safari, which Snapchat for Web accepts on macOS; on Linux this is UNTESTED.
To try something else:
    JASETTE_SNAPCHAT_AGENT=chrome   a recent Chrome on Linux
    JASETTE_SNAPCHAT_AGENT=safari   Safari on macOS
    JASETTE_SNAPCHAT_AGENT="Mozilla/5.0 ..."   any string
An engine claiming to be another browser can be spotted: prefer the default.

Exit code: 0 if the cookies were written, 1 if the window was closed before
(nothing is written on standard output).

The browsing data stays in ~/.local/share/jasette/connexion-snapchat (Snap
remembers the device next time). Nothing else is read.
"""
import json
import os
import re
import shutil
import sys
import time
from pathlib import Path
from urllib.parse import urlparse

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

DEBUT = "https://web.snapchat.com/"
# Where the cookies live (accounts.snapchat.com holds the session).
DOMAINES = [
    "https://accounts.snapchat.com/",
    "https://web.snapchat.com/",
    "https://www.snapchat.com/",
    "https://snapchat.com/",
]
SESSION = "__Host-sc-a-auth-session"
# Set by Snapchat for Web once the chat has loaded; the live (duplex) socket
# is refused (401) without them. Wait for them, up to ATTENTE_WEB seconds.
REQUIS_DIRECT = ("sc_at", "_scid")
ATTENTE_WEB = 45
# The pages where the login is not finished.
EN_COURS = ("accounts.snapchat.com",)
NOM_VALIDE = re.compile(r"^[A-Za-z0-9_.\-]{1,128}$")
HOTE_VALIDE = re.compile(r"^\.?([a-z0-9-]+\.)*snapchat\.com$")

AGENTS = {
    "chrome": "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36",
    "safari": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15",
}

AVERTISSEMENT = (
    "<b>Snapchat dans Jasette est expérimental.</b> Client non officiel : les conditions de Snap "
    "l'interdisent et le compte peut être limité, verrouillé ou banni. Utilisez un compte de test. "
    "Jasette ne voit pas votre mot de passe.\n"
    "<b>Snapchat in Jasette is experimental.</b> Unofficial client: Snap's terms forbid it and the "
    "account can be limited, locked or banned. Use a test account. Jasette never sees your password."
)

DONNEES = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local" / "share") / "jasette" / "connexion-snapchat"


def connexion_finie(uri):
    """Back on Snapchat for Web (not on accounts.snapchat.com's login pages)."""
    try:
        u = urlparse(uri)
    except ValueError:
        return False
    if u.scheme != "https":
        return False
    hote = (u.hostname or "").lower()
    if hote in EN_COURS:
        return False
    if hote == "web.snapchat.com":
        return True
    return hote in ("www.snapchat.com", "snapchat.com") and u.path.startswith("/web")


def agent_choisi():
    v = os.environ.get("JASETTE_SNAPCHAT_AGENT", "").strip()
    if not v:
        return None
    return AGENTS.get(v.lower(), v if v.startswith("Mozilla/") else None)


class Connexion(Gtk.ApplicationWindow):
    def __init__(self, app):
        super().__init__(application=app, title="Connexion à Snapchat (expérimental) — Jasette")
        self.set_default_size(1200, 860)
        # Always a fresh sign-in: a session kept from an earlier window may
        # already be dead on Snap's side (the bridge rotates it), and the
        # window would hand it back at once without letting the user log in.
        shutil.rmtree(DONNEES, ignore_errors=True)
        DONNEES.mkdir(parents=True, exist_ok=True, mode=0o700)
        os.chmod(DONNEES, 0o700)
        session = WebKit.NetworkSession.new(str(DONNEES / "donnees"), str(DONNEES / "cache"))
        cookies = session.get_cookie_manager()
        cookies.set_persistent_storage(str(DONNEES / "cookies.sqlite"), WebKit.CookiePersistentStorage.SQLITE)
        cookies.set_accept_policy(WebKit.CookieAcceptPolicy.ALWAYS)
        self.cookies = cookies
        self.fini = False
        self.arrivee_web = None
        self.lecture = False
        self.agent = None

        self.vue = WebKit.WebView(network_session=session)

        sans_passkey(self.vue)
        reglages = self.vue.get_settings()
        agent = agent_choisi()
        if agent:
            reglages.set_user_agent(agent)
        reglages.set_enable_developer_extras(False)
        self.vue.connect("load-changed", self.charge)
        self.vue.connect("notify::uri", lambda v, _p: self.verifier())
        self.vue.set_vexpand(True)

        bandeau = Gtk.Label()
        bandeau.set_markup(AVERTISSEMENT)
        bandeau.set_wrap(True)
        bandeau.set_xalign(0)
        bandeau.set_margin_start(12)
        bandeau.set_margin_end(12)
        bandeau.set_margin_top(8)
        bandeau.set_margin_bottom(8)
        cadre = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
        cadre.add_css_class("jasette-avertissement")
        cadre.append(bandeau)
        css = Gtk.CssProvider()
        css.load_from_data(
            b".jasette-avertissement { background: #FFFC00; color: #000000; }"
            b".jasette-avertissement label { color: #000000; }",
            -1,
        )
        Gtk.StyleContext.add_provider_for_display(
            self.get_display(), css, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION
        )

        boite = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
        boite.append(cadre)
        boite.append(self.vue)
        self.set_child(boite)
        self.connect("close-request", self.fermee)
        # The cookies sometimes arrive after the last URL change.
        GLib.timeout_add_seconds(2, self.minuterie)
        self.vue.load_uri(DEBUT)

    def fermee(self, _fen):
        if not self.fini:
            print("jasette-connexion-snapchat : fenêtre fermée sans connexion", file=sys.stderr)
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
        hotes = {}
        restants = list(DOMAINES)

        def suivant():
            if not restants:
                self.lecture = False
                self.connecte(trouves, hotes)
                return
            self.cookies.get_cookies(restants.pop(0), None, recu)

        def recu(mgr, res):
            try:
                for ck in mgr.get_cookies_finish(res):
                    nom = ck.get_name()
                    hote = (ck.get_domain() or "").lower()
                    if not NOM_VALIDE.match(nom) or not HOTE_VALIDE.match(hote):
                        continue
                    if not ck.get_value():
                        continue
                    # Two cookies with one name (host-only on accounts.,
                    # and .snapchat.com): keep the parent-domain one, the
                    # one the browser sends to the duplex socket and gRPC.
                    if nom not in trouves or (hote.startswith(".") and not hotes[nom].startswith(".")):
                        trouves[nom] = ck.get_value()
                        hotes[nom] = hote
            except GLib.Error as e:
                print(f"jasette-connexion-snapchat : {e.message}", file=sys.stderr)
            suivant()

        suivant()

    def connecte(self, trouves, hotes):
        if self.fini or SESSION not in trouves:
            # Not logged in yet: the timer checks again.
            return
        if not connexion_finie(self.vue.get_uri() or ""):
            return
        if self.arrivee_web is None:
            self.arrivee_web = time.monotonic()
        manquants = [n for n in REQUIS_DIRECT if n not in trouves]
        if manquants and time.monotonic() - self.arrivee_web < ATTENTE_WEB:
            # The chat is still loading: the timer reads the cookies again.
            return
        if manquants:
            print("jasette-connexion-snapchat : témoins manquants / missing cookies: " + ",".join(manquants), file=sys.stderr)
        if self.agent is None:
            self.lire_agent()
            return
        self.fini = True
        trouves["jasette_user_agent"] = self.agent
        trouves["jasette_cookie_hosts"] = json.dumps(hotes, separators=(",", ":"))
        print(json.dumps({"cookies": trouves, "platform": "snapchat"}), flush=True)
        self.get_application().quit()


def main():
    app = Gtk.Application(application_id="ca.jasette.ConnexionSnapchat")
    etat = {"fen": None}

    def active(a):
        etat["fen"] = Connexion(a)
        etat["fen"].present()

    app.connect("activate", active)
    app.run([sys.argv[0]])
    sys.exit(0 if etat["fen"] is not None and etat["fen"].fini else 1)


if __name__ == "__main__":
    main()
