#!/usr/bin/env python3
"""Jasette — the Slack login window.

Opens https://app.slack.com/. The user signs in there themselves (email
code, password, SSO, two-factor authentication included), in one or more
workspaces. As soon as a workspace is open, the « Terminer » button in the
title bar becomes available; the user can still sign in to other workspaces
first (« Ajouter un espace de travail » in Slack's menu, or
https://app.slack.com/ again). On « Terminer », the window writes a single
JSON line on its standard output:

    {"cookies": {"d": "xoxd-...", "d-s": "...",
                 "jasette_equipes": "[{\\"id\\":\\"T...\\",\\"token\\":\\"xoxc-...\\",
                                       \\"name\\":\\"...\\",\\"domain\\":\\"...\\",\\"url\\":\\"...\\"}]",
                 "jasette_user_agent": "Mozilla/5.0 ..."},
     "platform": "slack"}

and closes. Jasette passes it to the jasette-slack bridge:
    {"cmd":"login","cookies":<cookies>,"platform":"slack"}

« d » (and « d-s ») are slack.com's session cookies. « jasette_equipes » is
not a cookie: the workspaces the Slack web client keeps in localStorage
(« localConfig_v2 », its « teams » map: one xoxc- token per workspace), as
a JSON string. « jasette_user_agent »: this window's user agent, which the
bridge reuses. The bridge keeps all of it in <data>/slack/session.json
(0600).

Exit code: 0 if the session was written, 1 if the window was closed before
(nothing is written on standard output).

The browsing data stays in ~/.local/share/jasette/connexion-slack (Slack
remembers you next time). Nothing else is read.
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

DEBUT = "https://app.slack.com/"
DOMAINES = ["https://app.slack.com/", "https://slack.com/"]
ID_EQUIPE = re.compile(r"^[TE][A-Z0-9]{1,30}$")
DOMAINE = re.compile(r"^[a-z0-9][a-z0-9-]{0,62}$")

DONNEES = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local" / "share") / "jasette" / "connexion-slack"

# Read in the page: the web client's workspaces (only what the bridge needs).
LIRE_EQUIPES = """
(() => {
  try {
    const c = JSON.parse(localStorage.getItem("localConfig_v2") || "{}");
    const l = [];
    for (const [id, t] of Object.entries(c.teams || {})) {
      if (!t || typeof t.token !== "string" || !t.token.startsWith("xoxc-")) continue;
      l.push({id: t.id || id, token: t.token, name: t.name || "", domain: t.domain || "", url: t.url || ""});
    }
    return JSON.stringify(l);
  } catch (e) {
    return "[]";
  }
})()
"""


def est_slack(uri):
    return uri.startswith("https://app.slack.com/") or re.match(r"^https://[a-z0-9-]+\.slack\.com/", uri or "") is not None


def equipes_valides(brut):
    """The workspaces read from the page, checked."""
    try:
        liste = json.loads(brut)
    except (TypeError, ValueError):
        return []
    vues, sortie = set(), []
    for t in liste if isinstance(liste, list) else []:
        if not isinstance(t, dict):
            continue
        ident, jeton = str(t.get("id", "")), str(t.get("token", ""))
        if not ID_EQUIPE.match(ident) or not jeton.startswith("xoxc-") or ident in vues:
            continue
        if any(c in jeton for c in " \r\n&;"):
            continue
        vues.add(ident)
        domaine = str(t.get("domain", "")).lower()
        sortie.append({
            "id": ident,
            "token": jeton,
            "name": str(t.get("name", ""))[:200],
            "domain": domaine if DOMAINE.match(domaine) else "",
            "url": str(t.get("url", ""))[:300],
        })
    return sortie


class Connexion(Gtk.ApplicationWindow):
    def __init__(self, app):
        super().__init__(application=app, title="Connexion à Slack — Jasette")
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
        self.equipes = []
        self.agent = None

        barre = Gtk.HeaderBar()
        self.bouton = Gtk.Button(label="Terminer")
        self.bouton.add_css_class("suggested-action")
        self.bouton.set_sensitive(False)
        self.bouton.set_tooltip_text("Ouvrez au moins un espace de travail Slack")
        self.bouton.connect("clicked", lambda _b: self.terminer())
        barre.pack_end(self.bouton)
        self.set_titlebar(barre)

        self.vue = WebKit.WebView(network_session=session)

        sans_passkey(self.vue)
        reglages = self.vue.get_settings()
        if os.environ.get("JASETTE_SLACK_AGENT"):
            reglages.set_user_agent(os.environ["JASETTE_SLACK_AGENT"])
        reglages.set_enable_developer_extras(False)
        self.vue.connect("load-changed", self.charge)
        # « Se connecter avec Google / Apple » (SSO): a popup window.
        self.vue.connect("create", self.surgissante)
        self.set_child(self.vue)
        self.connect("close-request", self.fermee)
        # The web client writes localConfig_v2 after loading: we look regularly.
        GLib.timeout_add_seconds(2, self.minuterie)
        self.vue.load_uri(DEBUT)

    def surgissante(self, vue, _action):
        """A popup window (Google, Apple or company SSO), tied to the main view."""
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
            print("jasette-connexion-slack : fenêtre fermée sans connexion", file=sys.stderr)
            self.get_application().quit()
        return False

    def minuterie(self):
        if self.fini:
            return False
        self.lire_equipes()
        return True

    def charge(self, _vue, evenement):
        if evenement == WebKit.LoadEvent.FINISHED:
            if self.agent is None:
                self.lire_agent()
            self.lire_equipes()

    def lire_agent(self):
        def fini(vue, res):
            try:
                val = vue.evaluate_javascript_finish(res)
                texte = val.to_string() if val is not None else ""
            except GLib.Error:
                return
            if texte and texte.startswith("Mozilla/"):
                self.agent = texte[:400]
        self.vue.evaluate_javascript("navigator.userAgent", -1, None, None, None, fini)

    def lire_equipes(self):
        if not est_slack(self.vue.get_uri() or ""):
            return

        def fini(vue, res):
            try:
                val = vue.evaluate_javascript_finish(res)
                texte = val.to_string() if val is not None else "[]"
            except GLib.Error:
                return
            equipes = equipes_valides(texte)
            if not equipes:
                return
            connues = {e["id"] for e in self.equipes}
            for e in equipes:
                if e["id"] in connues:
                    # The token may have been renewed: keep the latest.
                    self.equipes = [e if x["id"] == e["id"] else x for x in self.equipes]
                else:
                    self.equipes.append(e)
            n = len(self.equipes)
            self.bouton.set_sensitive(True)
            self.bouton.set_label("Terminer" if n == 1 else f"Terminer ({n} espaces)")
            self.bouton.set_tooltip_text(", ".join(e["name"] or e["domain"] or e["id"] for e in self.equipes))

        self.vue.evaluate_javascript(LIRE_EQUIPES, -1, None, None, None, fini)

    def terminer(self):
        if self.fini or not self.equipes:
            return
        trouves = {}
        restants = list(DOMAINES)

        def suivant():
            if not restants:
                self.connecte(trouves)
                return
            self.cookies.get_cookies(restants.pop(0), None, recu)

        def recu(mgr, res):
            try:
                for ck in mgr.get_cookies_finish(res):
                    nom = ck.get_name()
                    if nom in ("d", "d-s") and nom not in trouves and ck.get_value():
                        trouves[nom] = ck.get_value()
            except GLib.Error as e:
                print(f"jasette-connexion-slack : {e.message}", file=sys.stderr)
            suivant()

        suivant()

    def connecte(self, trouves):
        if self.fini:
            return
        if "d" not in trouves:
            self.bouton.set_tooltip_text("Session Slack pas encore prête : réessayez dans un instant")
            return
        self.fini = True
        trouves["jasette_equipes"] = json.dumps(self.equipes)
        if self.agent:
            trouves["jasette_user_agent"] = self.agent
        print(json.dumps({"cookies": trouves, "platform": "slack"}), flush=True)
        self.get_application().quit()


def main():
    app = Gtk.Application(application_id="ca.jasette.ConnexionSlack")
    etat = {"fen": None}

    def active(a):
        etat["fen"] = Connexion(a)
        etat["fen"].present()

    app.connect("activate", active)
    app.run([sys.argv[0]])
    sys.exit(0 if etat["fen"] is not None and etat["fen"].fini else 1)


if __name__ == "__main__":
    main()
