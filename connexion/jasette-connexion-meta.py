#!/usr/bin/env python3
"""Jasette — the Messenger (Meta) login window.

Opens messenger.com (or facebook.com if Meta redirects there). Once logged in,
when the page reaches the inbox, it writes a single JSON line on its standard
output:

    {"cookies": {"c_user": "...", "xs": "...", "datr": "...", ...},
     "platform": "messenger" | "facebook"}

then closes. Jasette passes it to the jasette-meta bridge:
    {"cmd":"login","cookies":<cookies>,"platform":<platform>}

Exit code: 0 if the cookies were written, 1 if the window was
closed before (nothing is written on standard output).

The browsing data stays in ~/.local/share/jasette/connexion-meta
(Meta remembers you next time). Nothing else is read.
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

DEBUT = {
    "messenger": "https://www.messenger.com/?no_redirect=true",
    "facebook": "https://www.facebook.com/messages/",
    "instagram": "https://www.instagram.com/direct/inbox/",
}
# The pages where we are logged in (same patterns as mautrix-meta).
ARRIVEE = {
    "messenger": re.compile(r"^https://www\.messenger\.com/(?:e2ee/)?(?:t/[0-9]+/?)?(?:\?.*)?$"),
    "facebook": re.compile(r"^https://www\.facebook\.com/(?:messages/(?:e2ee/)?(?:t/[0-9]+/?)?)?(?:\?.*)?$"),
}
DOMAINES = {
    "messenger": ["https://www.messenger.com/", "https://messenger.com/", "https://www.facebook.com/"],
    "facebook": ["https://www.facebook.com/", "https://facebook.com/", "https://www.messenger.com/"],
    "instagram": ["https://www.instagram.com/", "https://instagram.com/"],
}
VOULUS = {"c_user", "xs", "datr", "fr", "sb", "wd", "dpr", "presence",
          "sessionid", "csrftoken", "ds_user_id", "mid", "ig_did", "rur", "shbid", "shbts"}
REQUIS_PAR = {
    "messenger": {"c_user", "xs", "datr"},
    "facebook": {"c_user", "xs", "datr"},
    "instagram": {"sessionid", "csrftoken", "ds_user_id"},
}
# The bridge talks to Meta as Chrome: the window presents itself the same way.
AGENT = ("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) "
         "Chrome/141.0.0.0 Safari/537.36")

DONNEES = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local" / "share") / "jasette" / "connexion-meta"


def plateforme_de(uri):
    if uri.startswith("https://www.instagram.com/") or uri.startswith("https://instagram.com/"):
        return "instagram"
    if uri.startswith("https://www.facebook.com/") or uri.startswith("https://facebook.com/"):
        return "facebook"
    if uri.startswith("https://www.messenger.com/") or uri.startswith("https://messenger.com/"):
        return "messenger"
    return None


class Connexion(Gtk.ApplicationWindow):
    def __init__(self, app, plateforme):
        titre = "Instagram" if plateforme == "instagram" else "Messenger"
        super().__init__(application=app, title=f"Connexion à {titre} — Jasette")
        self.set_default_size(560, 760)
        # The new profile must not reuse or overwrite the first login.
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
        self.demandee = plateforme
        self.vers_messages = False

        self.vue = WebKit.WebView(network_session=session)

        sans_passkey(self.vue)
        reglages = self.vue.get_settings()
        reglages.set_user_agent(AGENT)
        reglages.set_enable_developer_extras(False)
        self.vue.connect("load-changed", self.charge)
        # Messenger is a single-page app: the URL changes without a
        # new load. We also check when the URL changes.
        self.vue.connect("notify::uri", lambda v, _p: self.verifier())
        self.set_child(self.vue)
        self.connect("close-request", self.fermee)
        # The login page has the same URL as the inbox:
        # we recheck the cookies every 2 seconds.
        GLib.timeout_add_seconds(2, self.minuterie)
        self.vue.load_uri(DEBUT[plateforme])

    def fermee(self, _fen):
        if not self.fini:
            print("jasette-connexion-meta : fenêtre fermée sans connexion", file=sys.stderr)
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
        if self.fini or self.lecture:
            return
        # Logged in = the c_user and xs cookies exist, whatever page is
        # shown (Messenger often changes its URLs).
        uri = self.vue.get_uri() or ""
        if uri != getattr(self, "derniere", None):
            self.derniere = uri
            print(f"jasette-connexion-meta : page {uri.split('?')[0]} chargement={self.vue.is_loading()}", file=sys.stderr)
        plat = plateforme_de(uri)
        if plat is None:
            return
        # facebook.com: old cookies (closed session) can stay in
        # the jar; we only accept the fully loaded messages page
        # (not login.php nor a redirect in progress).
        # Same for messenger.com: its login page is also on messenger.com,
        # and facebook.com's cookies (a Facebook login) are not a Messenger one.
        if plat in ARRIVEE and (self.vue.is_loading() or not ARRIVEE[plat].match(uri)):
            # Messenger now sends its logins to facebook.com, where its
            # cross-site steps (two-step verification…) show « This content
            # isn't available »: at the first facebook.com page, the Facebook
            # login itself takes over (facebook.com/messages/, platform « facebook »).
            if plat == "facebook" and self.demandee == "messenger" and not self.vers_messages:
                self.vers_messages = True
                self.vue.load_uri(DEBUT["facebook"])
            return
        self.lire_cookies(plat)

    def lire_cookies(self, plat):
        self.lecture = True
        trouves = {}
        restants = list(DOMAINES[plat])
        domaine = {"actuel": ""}

        def suivant():
            if not restants:
                self.lecture = False
                self.terminer(trouves, plat)
                return
            domaine["actuel"] = restants.pop(0)
            self.cookies.get_cookies(domaine["actuel"], None, recu)

        def recu(mgr, res):
            # The other site's session (c_user, xs…) is not this platform's:
            # from it, only the browser cookies (datr…).
            etranger = plateforme_de(domaine["actuel"]) != plat
            try:
                for ck in mgr.get_cookies_finish(res):
                    nom = ck.get_name()
                    if etranger and nom in ("c_user", "xs", "fr", "presence"):
                        continue
                    if nom in VOULUS and nom not in trouves:
                        trouves[nom] = ck.get_value()
            except GLib.Error as e:
                print(f"jasette-connexion-meta : {e.message}", file=sys.stderr)
            suivant()

        suivant()

    def terminer(self, trouves, plat):
        if not REQUIS_PAR[plat].issubset(trouves):
            # Home page not logged in yet: the timer checks again.
            return
        self.fini = True
        print(json.dumps({"cookies": trouves, "platform": plat}), flush=True)
        self.get_application().quit()


def main():
    plateforme = "messenger"
    if "--facebook" in sys.argv[1:]:
        plateforme = "facebook"
    if "--instagram" in sys.argv[1:]:
        plateforme = "instagram"
    app = Gtk.Application(application_id="ca.jasette.ConnexionMeta")
    etat = {"fen": None}

    def active(a):
        etat["fen"] = Connexion(a, plateforme)
        etat["fen"].present()

    app.connect("activate", active)
    app.run([sys.argv[0]])
    sys.exit(0 if etat["fen"] is not None and etat["fen"].fini else 1)


if __name__ == "__main__":
    main()
