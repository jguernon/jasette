#!/usr/bin/env python3
"""Jasette — the Matrix single sign-on (SSO) window.

For homeservers that log in through a web page (company accounts, Google,
GitHub… configured on the server) instead of a password:

    jasette-connexion-matrix.py <server name or https:// address>

Finds the client API address (.well-known/matrix/client), opens
<homeserver>/_matrix/client/v3/login/sso/redirect?redirectUrl=<RETOUR>,
lets the user log in there themselves, and catches the final redirect to
RETOUR (never loaded: intercepted in « decide-policy ») which carries the
one-time « loginToken ». Then writes a single JSON line on standard output:

    {"server": "https://matrix.example.org", "login_token": "..."}

and closes. Jasette passes it to the jasette-matrix bridge:
    {"cmd":"login","server":<server>,"login_token":<login_token>}

The token is short-lived and single-use; the bridge exchanges it for its own
access token (m.login.token). Exit code: 0 if a token was written, 1 if the
window was closed before.

Browsing data is ephemeral (nothing kept on disk). Nothing else is read.
"""
import json
import sys
import urllib.parse
import urllib.request

import gi
gi.require_version("Gtk", "4.0")
gi.require_version("WebKit", "6.0")
from gi.repository import Gtk, WebKit  # noqa: E402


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

# The redirect target: a fixed local address that is never actually loaded.
RETOUR = "http://localhost/jasette-matrix-sso"


def adresse_client(serveur):
    """The homeserver's client API base URL (follows .well-known)."""
    serveur = serveur.strip().rstrip("/")
    if serveur.startswith("https://") or serveur.startswith("http://"):
        return serveur
    base = "https://" + serveur
    try:
        with urllib.request.urlopen(base + "/.well-known/matrix/client", timeout=15) as r:
            donnees = json.loads(r.read(65536).decode("utf-8"))
        url = donnees.get("m.homeserver", {}).get("base_url", "")
        if url.startswith("https://"):
            return url.rstrip("/")
    except Exception:  # no .well-known: the server itself
        pass
    return base


class Connexion(Gtk.ApplicationWindow):
    def __init__(self, app, serveur):
        super().__init__(application=app, title="Connexion à Matrix — Jasette")
        self.set_default_size(520, 760)
        self.fini = False
        self.serveur = serveur
        session = WebKit.NetworkSession.new_ephemeral()
        self.vue = WebKit.WebView(network_session=session)
        sans_passkey(self.vue)
        self.vue.get_settings().set_enable_developer_extras(False)
        self.vue.connect("decide-policy", self.politique)
        self.vue.connect("create", self.surgissante)
        self.set_child(self.vue)
        self.connect("close-request", self.fermee)
        debut = serveur + "/_matrix/client/v3/login/sso/redirect?" + urllib.parse.urlencode({"redirectUrl": RETOUR})
        self.vue.load_uri(debut)

    def surgissante(self, vue, _action):
        """A popup window (some identity providers open one)."""
        nouvelle = WebKit.WebView(related_view=vue)
        nouvelle.connect("decide-policy", self.politique)
        fen = Gtk.Window(title="Connexion — Jasette", transient_for=self)
        fen.set_default_size(500, 680)
        fen.set_child(nouvelle)
        nouvelle.connect("ready-to-show", lambda _v: fen.present())
        nouvelle.connect("close", lambda _v: fen.destroy())
        return nouvelle

    def politique(self, _vue, decision, genre):
        if genre not in (WebKit.PolicyDecisionType.NAVIGATION_ACTION, WebKit.PolicyDecisionType.NEW_WINDOW_ACTION):
            return False
        uri = decision.get_navigation_action().get_request().get_uri() or ""
        if not uri.startswith(RETOUR):
            return False
        decision.ignore()
        jeton = urllib.parse.parse_qs(urllib.parse.urlparse(uri).query).get("loginToken", [""])[0]
        if jeton and not self.fini:
            self.fini = True
            print(json.dumps({"server": self.serveur, "login_token": jeton}), flush=True)
            self.get_application().quit()
        return True

    def fermee(self, _fen):
        if not self.fini:
            print("jasette-connexion-matrix : fenêtre fermée sans connexion", file=sys.stderr)
            self.get_application().quit()
        return False


def main():
    if len(sys.argv) < 2 or not sys.argv[1].strip():
        print("usage : jasette-connexion-matrix.py <serveur>", file=sys.stderr)
        sys.exit(2)
    serveur = adresse_client(sys.argv[1])
    app = Gtk.Application(application_id="ca.jasette.ConnexionMatrix")
    etat = {"fen": None}

    def active(a):
        etat["fen"] = Connexion(a, serveur)
        etat["fen"].present()

    app.connect("activate", active)
    app.run([sys.argv[0]])
    sys.exit(0 if etat["fen"] is not None and etat["fen"].fini else 1)


if __name__ == "__main__":
    main()
