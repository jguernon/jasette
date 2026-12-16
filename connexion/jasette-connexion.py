#!/usr/bin/env python3
"""Jasette — the Google login window.

Opens Google's login page (the same path as messages.google.com).
Once logged in, when the page reaches messages.google.com, it writes
Google's session cookies as JSON on its standard output and closes.
Jasette passes them to the bridge, which then asks the phone to confirm with
an emoji. Just before, the page makes the BotGuard token Google may ask for
at pairing (connexion/botguard.js, given in JASETTE_BOTGUARD_JS): « botguard »
in the same JSON, empty when it could not.

The browsing data stays in ~/.local/share/jasette/connexion
(Google remembers you next time). Nothing else is read.
"""
import json
import os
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

DEBUT = "https://accounts.google.com/AccountChooser?continue=https://messages.google.com/web/config"
VOULUS = {"SID", "HSID", "SSID", "APISID", "SAPISID", "OSID", "__Secure-1PSIDTS"}
REQUIS = {"SID", "HSID", "SSID", "APISID", "SAPISID", "OSID"}
# Google sometimes refuses « embedded » browsers: we present ourselves as Firefox.
AGENT = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"

# The script that makes the token, and how long we wait for it (seconds).
BOTGUARD_JS = os.environ.get("JASETTE_BOTGUARD_JS", "")
PATIENCE = 15

DONNEES = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local" / "share") / "jasette" / "connexion"


class Connexion(Gtk.ApplicationWindow):
    def __init__(self, app):
        super().__init__(application=app, title="Connexion à Google — Jasette")
        self.set_default_size(520, 720)
        DONNEES.mkdir(parents=True, exist_ok=True, mode=0o700)
        session = WebKit.NetworkSession.new(str(DONNEES / "donnees"), str(DONNEES / "cache"))
        cookies = session.get_cookie_manager()
        cookies.set_persistent_storage(str(DONNEES / "cookies.sqlite"), WebKit.CookiePersistentStorage.SQLITE)
        cookies.set_accept_policy(WebKit.CookieAcceptPolicy.ALWAYS)
        self.cookies = cookies
        self.fini = False
        self.jeton_demande = False

        self.vue = WebKit.WebView(network_session=session)

        sans_passkey(self.vue)
        reglages = self.vue.get_settings()
        reglages.set_user_agent(AGENT)
        reglages.set_enable_developer_extras(False)
        self.vue.connect("load-changed", self.charge)
        self.set_child(self.vue)
        self.vue.load_uri(DEBUT)

    def charge(self, vue, evenement):
        if evenement != WebKit.LoadEvent.FINISHED or self.fini:
            return
        uri = vue.get_uri() or ""
        if uri.startswith("https://messages.google.com/"):
            self.lire_cookies()

    def lire_cookies(self):
        trouves = {}
        restants = ["https://messages.google.com/", "https://www.google.com/", "https://accounts.google.com/"]

        def suivant():
            if not restants:
                self.terminer(trouves)
                return
            self.cookies.get_cookies(restants.pop(0), None, recu)

        def recu(mgr, res):
            try:
                for ck in mgr.get_cookies_finish(res):
                    nom = ck.get_name()
                    if nom in VOULUS and nom not in trouves:
                        trouves[nom] = ck.get_value()
            except GLib.Error as e:
                print(f"jasette-connexion : {e.message}", file=sys.stderr)
            suivant()

        suivant()

    def terminer(self, trouves):
        if not REQUIS.issubset(trouves):
            manque = ", ".join(sorted(REQUIS - set(trouves)))
            print(f"jasette-connexion : cookies manquants ({manque}), on attend", file=sys.stderr)
            return
        if self.jeton_demande:
            return
        self.jeton_demande = True
        if not BOTGUARD_JS:
            self.envoyer(trouves, "")
            return
        fin = GLib.get_monotonic_time() + PATIENCE * 1_000_000

        def lu(vue, res):
            jeton = ""
            try:
                jeton = vue.evaluate_javascript_finish(res).to_string()
            except GLib.Error as e:
                print(f"jasette-connexion : jeton : {e.message}", file=sys.stderr)
            if jeton.startswith("{") or GLib.get_monotonic_time() >= fin:
                self.envoyer(trouves, jeton if jeton.startswith("{") else "")
            else:
                GLib.timeout_add(300, demander)

        def demander():
            self.vue.evaluate_javascript(BOTGUARD_JS + "\nwindow.__jasetteBotguard", -1, None, None, None, lu)
            return False

        demander()

    def envoyer(self, trouves, jeton):
        if self.fini:
            return
        self.fini = True
        print(json.dumps({"cookies": trouves, "botguard": jeton}), flush=True)
        self.get_application().quit()


def main():
    app = Gtk.Application(application_id="ca.jasette.Connexion")
    app.connect("activate", lambda a: Connexion(a).present())
    sys.exit(app.run([sys.argv[0]]))


if __name__ == "__main__":
    main()
