#!/usr/bin/env python3
"""Jasette — the TikTok login window (experimental).

Opens https://www.tiktok.com/login. The user logs in there themselves
(QR code, password, captcha and verification included). Once logged in (the
sessionid cookie exists on tiktok.com), the window writes a single JSON line
on its standard output:

    {"cookies": {"sessionid": "...", "ttwid": "...", "msToken": "...", ...,
                 "jasette_user_agent": "Mozilla/5.0 ...", "jasette_wid": "...",
                 "jasette_region": "CA", "jasette_langue": "fr-CA",
                 "jasette_fuseau": "America/Toronto"},
     "platform": "tiktok"}

and closes. Jasette passes it to the jasette-tiktok bridge:
    {"cmd":"login","cookies":<cookies>,"platform":"tiktok"}

The `jasette_*` fields are not cookies: they are what this window says about
itself to tiktok.com (user agent, « web id » given by TikTok, region, language,
time zone), which the bridge reuses to look like the same browser session. The
bridge keeps everything in <data>/tiktok/session.json (0600).

Exit code: 0 if the cookies were written, 1 if the window was
closed before (nothing is written on standard output).

The browsing data goes in ~/.local/share/jasette/connexion-tiktok, erased
each time the window opens: Jasette only opens it to sign in, and an earlier
session (TikTok's, or Google's) would close it at once on the same account,
with no way to choose another one. Nothing else is read.
"""
import json
import os
import re
import shutil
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

DEBUT = "https://www.tiktok.com/login"
DOMAINES = ["https://www.tiktok.com/", "https://tiktok.com/"]
# Without it, TikTok does not recognize the session.
REQUIS = {"sessionid"}
NOM_VALIDE = re.compile(r"^[A-Za-z0-9_.\-]{1,64}$")
# How many checks (2 s each) wait for the page after the login, and for the
# « web id » it carries, before doing without.
PATIENCE = 6

# What the page knows about this browser (the website's own start-up data).
PORTRAIT_JS = r"""(function () {
  var r = { ua: navigator.userAgent, langue: navigator.language || "" };
  try { r.fuseau = Intl.DateTimeFormat().resolvedOptions().timeZone || ""; } catch (e) {}
  try {
    var d = JSON.parse(document.getElementById("__UNIVERSAL_DATA_FOR_REHYDRATION__").textContent);
    var c = d["__DEFAULT_SCOPE__"]["webapp.app-context"];
    r.wid = String(c.wid || ""); r.region = String(c.region || "");
  } catch (e) {}
  return JSON.stringify(r);
})()"""

DONNEES = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local" / "share") / "jasette" / "connexion-tiktok"


def est_tiktok(uri):
    return uri.startswith("https://www.tiktok.com/") or uri.startswith("https://tiktok.com/")


def connexion_finie(uri):
    if not est_tiktok(uri):
        return False
    chemin = re.sub(r"^https://(www\.)?tiktok\.com", "", uri)
    return not any(chemin.startswith(p) for p in ("/login", "/signup"))


class Connexion(Gtk.ApplicationWindow):
    def __init__(self, app):
        super().__init__(application=app, title="Connexion à TikTok — Jasette")
        self.set_default_size(520, 760)
        shutil.rmtree(DONNEES, ignore_errors=True)  # always a new login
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
        self.portrait = {}
        self.essais = 0
        # The session the window already had when it opened (perhaps closed by TikTok since).
        self.ancienne = None

        self.vue = WebKit.WebView(network_session=session)

        sans_passkey(self.vue)
        reglages = self.vue.get_settings()
        # WebKit's own user agent: an engine claiming to be Chrome gets
        # spotted. JASETTE_TIKTOK_AGENT to try something else.
        if os.environ.get("JASETTE_TIKTOK_AGENT"):
            reglages.set_user_agent(os.environ["JASETTE_TIKTOK_AGENT"])
        reglages.set_enable_developer_extras(False)
        self.vue.connect("load-changed", self.charge)
        # « Continuer avec Google / Apple » (Continue with Google / Apple): a popup window.
        self.vue.connect("create", self.surgissante)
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
            print("jasette-connexion-tiktok : fenêtre fermée sans connexion", file=sys.stderr)
            self.get_application().quit()
        return False

    def minuterie(self):
        if self.fini:
            return False
        self.verifier()
        return True

    def charge(self, _vue, evenement):
        if evenement == WebKit.LoadEvent.FINISHED and est_tiktok(self.vue.get_uri() or ""):
            # Already there on the login page; the next one may not have it.
            self.lire_portrait(self.verifier)

    def lire_portrait(self, suite):
        """What this window says about itself, and TikTok's « web id » for it."""
        def fini(vue, res):
            try:
                val = vue.evaluate_javascript_finish(res)
                lu = json.loads(val.to_string()) if val is not None else {}
            except (GLib.Error, ValueError):
                lu = {}
            for cle, v in lu.items():
                if isinstance(v, str) and v:
                    self.portrait[cle] = v[:400]
            suite()
        self.vue.evaluate_javascript(PORTRAIT_JS, -1, None, None, None, fini)

    def verifier(self):
        if self.fini or self.lecture or not est_tiktok(self.vue.get_uri() or ""):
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
                print(f"jasette-connexion-tiktok : {e.message}", file=sys.stderr)
            suivant()

        suivant()

    def connecte(self, trouves):
        if self.ancienne is None:
            self.ancienne = trouves.get("sessionid", "")
        if self.fini or not REQUIS.issubset(trouves):
            # Not logged in yet: the timer checks again.
            return
        if not connexion_finie(self.vue.get_uri() or "") and trouves["sessionid"] == self.ancienne:
            # Still on the login page with an old session: TikTok wants a new login.
            return
        self.lecture = True

        def suite():
            self.lecture = False
            self.essais += 1
            attendre = self.essais < PATIENCE
            if attendre and (not connexion_finie(self.vue.get_uri() or "") or not self.portrait.get("wid")):
                return
            self.finir(trouves)
        self.lire_portrait(suite)

    def finir(self, trouves):
        if self.fini:
            return
        self.fini = True
        for champ, cle in (("ua", "user_agent"), ("wid", "wid"), ("region", "region"), ("langue", "langue"), ("fuseau", "fuseau")):
            if self.portrait.get(champ):
                trouves["jasette_" + cle] = self.portrait[champ]
        print(json.dumps({"cookies": trouves, "platform": "tiktok"}), flush=True)
        self.get_application().quit()


def main():
    app = Gtk.Application(application_id="ca.jasette.ConnexionTikTok")
    etat = {"fen": None}

    def active(a):
        etat["fen"] = Connexion(a)
        etat["fen"].present()

    app.connect("activate", active)
    app.run([sys.argv[0]])
    sys.exit(0 if etat["fen"] is not None and etat["fen"].fini else 1)


if __name__ == "__main__":
    main()
