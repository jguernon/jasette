#!/usr/bin/env python3
"""Jasette — the X (Twitter) login window.

Opens https://x.com/i/flow/login. Once logged in (the auth_token and
ct0 cookies exist on x.com or twitter.com), it asks for the X Chat passcode:
X now encrypts private messages, and this code (4 digits, chosen
in X Chat) opens the vault where X keeps the account's keys. Then it writes
a single JSON line on its standard output:

    {"cookies": {"auth_token": "...", "ct0": "...", "twid": "...", ...,
                 "jasette_pin": "1234"},
     "platform": "x"}

and closes. Jasette passes it to the jasette-x bridge:
    {"cmd":"login","cookies":<cookies>,"platform":"x"}

The passcode travels with the cookies (the UI passes them on as
is); the bridge strips it right away and never keeps it: it only keeps
the keys it was used to retrieve.

With --sans-code, the window does not ask for the code: it writes the cookies
as soon as it is logged in and closes (Jasette's UI then asks for the code
itself, and sends it to the bridge in « pin »).

Exit code: 0 if the cookies were written, 1 if the window was
closed before (nothing is written on standard output).

The browsing data stays in ~/.local/share/jasette/connexion-x
(X remembers you next time). Nothing else is read.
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

DEBUT = "https://x.com/i/flow/login"
DOMAINES = ["https://x.com/", "https://twitter.com/", "https://api.x.com/"]
# The ones without which X does not recognize the session (like mautrix-twitter).
REQUIS = {"auth_token", "ct0"}
# The ones we pass on to the bridge: twid gives the account id, the
# others make the bridge's requests look like the browser's.
VOULUS = REQUIS | {"twid", "kdt", "att", "guest_id", "guest_id_ads", "guest_id_marketing",
                   "personalization_id", "lang", "dnt", "d_prefs", "__cf_bm", "gt"}
# --sans-code: the UI asks for the code itself.
SANS_CODE = "--sans-code" in sys.argv[1:]
# The name under which the passcode travels among the cookies (see the bridge's login.go).
CLE_CODE = "jasette_pin"
# The bridge talks to X as Chrome: the window presents itself the same way.
AGENT = ("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) "
         "Chrome/141.0.0.0 Safari/537.36")

DONNEES = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local" / "share") / "jasette" / "connexion-x"


def est_x(uri):
    return any(uri.startswith(p) for p in (
        "https://x.com/", "https://www.x.com/", "https://twitter.com/",
        "https://www.twitter.com/", "https://mobile.x.com/", "https://mobile.twitter.com/"))


class Connexion(Gtk.ApplicationWindow):
    def __init__(self, app):
        super().__init__(application=app, title="Connexion à X — Jasette")
        self.set_default_size(560, 760)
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
        self.trouves = None  # the cookies, once logged in (waiting for the code)

        self.vue = WebKit.WebView(network_session=session)

        sans_passkey(self.vue)
        reglages = self.vue.get_settings()
        # No disguised user agent: X detects a WebKit engine claiming to be Chrome
        # and refuses the login after the password (« Something went
        # wrong »). We keep WebKit's own user agent, consistent with the engine.
        if os.environ.get("JASETTE_X_AGENT"):
            reglages.set_user_agent(os.environ["JASETTE_X_AGENT"])
        reglages.set_enable_developer_extras(False)
        self.vue.connect("load-changed", self.charge)
        # « Continuer avec Google / Apple » (Continue with Google / Apple) opens a popup window:
        # without it, X shows « Something went wrong ».
        self.vue.connect("create", self.surgissante)
        # X is a single-page app: the URL changes without a new
        # load. We also check when the URL changes.
        self.vue.connect("notify::uri", lambda v, _p: self.verifier())
        # If X refuses the login in this window (« Something went
        # wrong »), two fallbacks, only on a click: reuse the session
        # already open in Firefox, or paste auth_token and ct0 yourself.
        barre = Gtk.Box(orientation=Gtk.Orientation.HORIZONTAL, spacing=8)
        for m in ("top", "bottom", "start", "end"):
            getattr(barre, f"set_margin_{m}")(8)
        self.aide = Gtk.Label(label="X refuse la connexion ici ?", xalign=0)
        self.aide.set_hexpand(True)
        self.aide.set_wrap(True)
        barre.append(self.aide)
        b1 = Gtk.Button(label="Prendre ma session Firefox")
        b1.connect("clicked", lambda _b: self.depuis_firefox())
        barre.append(b1)
        b2 = Gtk.Button(label="Coller mes cookies")
        b2.connect("clicked", lambda _b: self.coller())
        barre.append(b2)
        boite = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
        boite.append(barre)
        self.vue.set_vexpand(True)
        boite.append(self.vue)
        self.set_child(boite)
        self.connect("close-request", self.fermee)
        # The cookies sometimes arrive after the last URL change:
        # we recheck every 2 seconds.
        GLib.timeout_add_seconds(2, self.minuterie)
        self.vue.load_uri(DEBUT)

    def surgissante(self, vue, _action):
        """A popup window (Google or Apple login), tied to the main
        view: same session, and X gets the response through window.opener."""
        # Google refuses « embedded » browsers that claim to be Chrome:
        # like the Google Messages window, we present ourselves as Firefox.
        # Its own settings: those of the X view do not change.
        reglages = WebKit.Settings()
        reglages.set_user_agent("Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")
        nouvelle = WebKit.WebView(related_view=vue, settings=reglages)
        fen = Gtk.Window(title="Connexion — Jasette", transient_for=self)
        fen.set_default_size(500, 680)
        fen.set_child(nouvelle)
        nouvelle.connect("ready-to-show", lambda _v: fen.present())
        nouvelle.connect("close", lambda _v: fen.destroy())
        return nouvelle

    # ---- Fallbacks: the Firefox session, or pasted cookies ----

    def depuis_firefox(self):
        """Reads, from this user's Firefox profiles, the x.com cookies
        of the most recently logged-in profile. Read-only (immutable),
        on a click; nothing is kept anywhere but in the bridge."""
        import glob
        import sqlite3
        racines = [Path.home() / ".mozilla/firefox", Path.home() / "snap/firefox/common/.mozilla/firefox",
                   Path.home() / ".var/app/org.mozilla.firefox/.mozilla/firefox"]
        meilleur, quand = None, -1
        for r in racines:
            for f in glob.glob(str(r / "*" / "cookies.sqlite")):
                try:
                    c = sqlite3.connect(f"file:{f}?immutable=1", uri=True)
                    lignes = c.execute(
                        "SELECT name, value, lastAccessed FROM moz_cookies WHERE "
                        "host IN ('x.com', '.x.com', 'twitter.com', '.twitter.com')").fetchall()
                    c.close()
                except sqlite3.Error:
                    continue
                vals = {n: v for n, v, _ in lignes if n in VOULUS and v}
                if not REQUIS.issubset(vals):
                    continue
                recent = max(a for n, _, a in lignes if n == "auth_token")
                if recent > quand:
                    meilleur, quand = vals, recent
        if meilleur is None:
            self.aide.set_text("Aucune session X trouvée dans Firefox : connecte-toi à x.com dans Firefox, puis réessaie.")
            return
        self.connecte(meilleur)

    def coller(self):
        fen = Gtk.Window(title="Cookies de X — Jasette", transient_for=self, modal=True)
        boite = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=10)
        for m in ("top", "bottom", "start", "end"):
            getattr(boite, f"set_margin_{m}")(20)
        info = Gtk.Label(label=(
            "Dans ton navigateur, connecté à x.com : outils de développement (F12) → "
            "Stockage / Application → Cookies → https://x.com. Copie les valeurs "
            "de auth_token et de ct0."))
        info.set_wrap(True)
        info.set_max_width_chars(50)
        boite.append(info)
        champs = {}
        for nom in ("auth_token", "ct0"):
            e = Gtk.PasswordEntry()
            e.set_show_peek_icon(True)
            e.set_property("placeholder-text", nom)
            champs[nom] = e
            boite.append(e)
        erreur = Gtk.Label()
        boite.append(erreur)
        ok = Gtk.Button(label="Continuer")
        ok.add_css_class("suggested-action")

        def valider(_b):
            vals = {n: e.get_text().strip() for n, e in champs.items()}
            if not all(vals.values()):
                erreur.set_text("Les deux valeurs sont nécessaires.")
                return
            fen.destroy()
            self.connecte(vals)

        ok.connect("clicked", valider)
        boite.append(ok)
        fen.set_child(boite)
        fen.present()

    def fermee(self, _fen):
        if not self.fini:
            print("jasette-connexion-x : fenêtre fermée sans connexion", file=sys.stderr)
            self.get_application().quit()
        return False

    def minuterie(self):
        if self.fini or self.trouves is not None:
            return False
        self.verifier()
        return True

    def charge(self, _vue, evenement):
        if evenement == WebKit.LoadEvent.FINISHED:
            self.verifier()

    def verifier(self):
        if self.fini or self.lecture or self.trouves is not None:
            return
        uri = self.vue.get_uri() or ""
        if not est_x(uri):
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
                print(f"jasette-connexion-x : {e.message}", file=sys.stderr)
            suivant()

        suivant()

    def connecte(self, trouves):
        if self.trouves is not None or not REQUIS.issubset(trouves):
            # Not logged in yet: the timer checks again.
            return
        self.trouves = trouves
        if SANS_CODE:
            self.fini = True
            print(json.dumps({"cookies": trouves, "platform": "x"}), flush=True)
            self.get_application().quit()
            return
        self.demander_code()

    # ---- The X Chat passcode ----

    def demander_code(self):
        boite = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=14)
        boite.set_margin_top(48)
        boite.set_margin_bottom(48)
        boite.set_margin_start(40)
        boite.set_margin_end(40)
        boite.set_valign(Gtk.Align.CENTER)

        titre = Gtk.Label()
        titre.set_markup("<span size='x-large' weight='bold'>Code d'accès X Chat</span>")
        boite.append(titre)

        texte = Gtk.Label(label=(
            "X chiffre maintenant tes messages privés. Pour que Jasette puisse "
            "les lire, entre le code d'accès (4 chiffres) que tu as choisi dans "
            "X Chat.\n\nIl sert une seule fois à récupérer tes clés ; Jasette ne "
            "le garde pas. Attention : X verrouille X Chat après quelques "
            "mauvais essais.\n\nPas encore de code ? Active d'abord X Chat dans "
            "l'application X ou sur x.com/messages."))
        texte.set_wrap(True)
        texte.set_justify(Gtk.Justification.CENTER)
        texte.set_max_width_chars(48)
        boite.append(texte)

        self.champ = Gtk.PasswordEntry()
        self.champ.set_show_peek_icon(True)
        self.champ.set_property("placeholder-text", "Code d'accès")
        self.champ.set_halign(Gtk.Align.CENTER)
        self.champ.set_size_request(220, -1)
        self.champ.connect("activate", lambda _c: self.valider())
        boite.append(self.champ)

        self.erreur = Gtk.Label()
        self.erreur.add_css_class("error")
        boite.append(self.erreur)

        bouton = Gtk.Button(label="Continuer")
        bouton.add_css_class("suggested-action")
        bouton.set_halign(Gtk.Align.CENTER)
        bouton.connect("clicked", lambda _b: self.valider())
        boite.append(bouton)

        self.set_child(boite)
        self.champ.grab_focus()

    def valider(self):
        code = self.champ.get_text().strip()
        if not code.isdigit() or len(code) < 4:
            self.erreur.set_text("Le code d'accès est fait de chiffres (au moins 4).")
            return
        self.fini = True
        cookies = dict(self.trouves)
        cookies[CLE_CODE] = code
        print(json.dumps({"cookies": cookies, "platform": "x"}), flush=True)
        self.get_application().quit()


def main():
    app = Gtk.Application(application_id="ca.jasette.ConnexionX")
    etat = {"fen": None}

    def active(a):
        etat["fen"] = Connexion(a)
        etat["fen"].present()

    app.connect("activate", active)
    app.run([sys.argv[0]])
    sys.exit(0 if etat["fen"] is not None and etat["fen"].fini else 1)


if __name__ == "__main__":
    main()
