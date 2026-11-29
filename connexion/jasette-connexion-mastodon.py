#!/usr/bin/env python3
"""Jasette — the Mastodon login window.

Usage: jasette-connexion-mastodon.py <authorization address>

The address comes from the jasette-mastodon bridge
({"ev":"login_step","step":"oauth","url":"https://<instance>/oauth/authorize?…"}).
The window opens it; the user logs in on their own instance (two-factor
authentication included) and clicks « Autoriser ». The instance then shows
the authorization code on its out-of-band page,
https://<instance>/oauth/authorize/native?code=…; the window reads the code
from that address, writes a single JSON line on its standard output:

    {"code": "...", "platform": "mastodon"}

and closes. Jasette passes it to the bridge:
    {"cmd":"login_code","code":<code>}

The bridge exchanges it (with its PKCE verifier, which never leaves the
bridge) for an access token.

Exit code: 0 if the code was written, 1 if the window was closed before
(nothing is written on standard output), 2 for a refused address.

Only https:// addresses are opened, and the code is only accepted from the
instance of the address given. The browsing data stays in
~/.local/share/jasette/connexion-mastodon (the instance remembers you next
time). No cookie is read.
"""
import json
import os
import sys
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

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

DONNEES = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local" / "share") / "jasette" / "connexion-mastodon"


def code_de(uri, hote):
    """The code, if uri is the instance's out-of-band page."""
    try:
        u = urlsplit(uri)
    except ValueError:
        return None
    if u.scheme != "https" or u.netloc.lower() != hote or u.path.rstrip("/") != "/oauth/authorize/native":
        return None
    codes = parse_qs(u.query).get("code") or []
    return codes[0] if codes and codes[0] else None


class Connexion(Gtk.ApplicationWindow):
    def __init__(self, app, adresse, hote):
        super().__init__(application=app, title=f"Connexion à Mastodon ({hote}) — Jasette")
        self.set_default_size(520, 760)
        self.hote = hote
        self.fini = False
        DONNEES.mkdir(parents=True, exist_ok=True, mode=0o700)
        os.chmod(DONNEES, 0o700)
        session = WebKit.NetworkSession.new(str(DONNEES / "donnees"), str(DONNEES / "cache"))
        cookies = session.get_cookie_manager()
        cookies.set_persistent_storage(str(DONNEES / "cookies.sqlite"), WebKit.CookiePersistentStorage.SQLITE)
        self.vue = WebKit.WebView(network_session=session)
        sans_passkey(self.vue)
        self.vue.get_settings().set_enable_developer_extras(False)
        self.vue.connect("notify::uri", lambda v, _p: self.verifier(v.get_uri() or ""))
        self.vue.connect("decide-policy", self.decision)
        self.set_child(self.vue)
        self.connect("close-request", self.fermee)
        self.vue.load_uri(adresse)

    def decision(self, _vue, decision, genre):
        """Never leave https (an instance may redirect to its SSO, which is fine)."""
        if genre == WebKit.PolicyDecisionType.NAVIGATION_ACTION:
            uri = decision.get_navigation_action().get_request().get_uri() or ""
            if self.verifier(uri):
                decision.ignore()
                return True
            if not uri.startswith("https://") and not uri.startswith("about:"):
                decision.ignore()
                return True
        return False

    def verifier(self, uri):
        if self.fini:
            return True
        code = code_de(uri, self.hote)
        if not code:
            return False
        self.fini = True
        print(json.dumps({"code": code, "platform": "mastodon"}), flush=True)
        self.get_application().quit()
        return True

    def fermee(self, _fen):
        if not self.fini:
            print("jasette-connexion-mastodon : fenêtre fermée sans connexion", file=sys.stderr)
            self.get_application().quit()
        return False


def main():
    if len(sys.argv) != 2:
        print("usage : jasette-connexion-mastodon.py <adresse d'autorisation>", file=sys.stderr)
        sys.exit(2)
    adresse = sys.argv[1]
    u = urlsplit(adresse)
    if u.scheme != "https" or not u.netloc or u.path.rstrip("/") != "/oauth/authorize":
        print("jasette-connexion-mastodon : adresse refusée (https://<instance>/oauth/authorize… attendue)", file=sys.stderr)
        sys.exit(2)
    hote = u.netloc.lower()
    app = Gtk.Application(application_id="ca.jasette.ConnexionMastodon")
    etat = {"fen": None}

    def active(a):
        etat["fen"] = Connexion(a, adresse, hote)
        etat["fen"].present()

    app.connect("activate", active)
    app.run([sys.argv[0]])
    sys.exit(0 if etat["fen"] is not None and etat["fen"].fini else 1)


if __name__ == "__main__":
    main()
