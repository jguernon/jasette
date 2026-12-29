#!/usr/bin/env python3
"""Interactive, isolated login for the experimental ChatGPT Dots connector.
Started by Jasette with a private output pipe. No existing browser profile.
"""
import json
import os
import sys
from urllib.parse import urlsplit

import gi
gi.require_version("Gtk", "4.0")
gi.require_version("WebKit", "6.0")
from gi.repository import Gio, Gtk, WebKit

class Connexion(Gtk.ApplicationWindow):
    def __init__(self, app, serveur):
        super().__init__(application=app, title="ChatGPT Dots — Jasette")
        self.set_default_size(690, 820)
        box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=10)
        self.set_child(box)
        self.info = Gtk.Label(wrap=True, xalign=0, margin_top=12, margin_start=16, margin_end=16)
        self.info.set_text(
            f"Connexion expérimentale au Dot principal via la bibliothèque de Beeper. "
            f"En choisissant « Relier mon Dot », tu autorises le serveur Jasette {serveur} "
            "à conserver une session ChatGPT renouvelable. Elle donne accès au-delà du Dot. "
            "Le fil et ses messages seront visibles sur tes appareils jumelés.")
        box.append(self.info)
        self.session = WebKit.NetworkSession.new_ephemeral()
        self.vue = WebKit.WebView(network_session=self.session)
        self.vue.set_vexpand(True)
        self.vue.get_settings().set_enable_developer_extras(False)
        box.append(self.vue)
        self.etat = Gtk.Label(label="Connecte-toi à ChatGPT dans cette fenêtre, puis relie ton Dot.", wrap=True)
        box.append(self.etat)
        actions = Gtk.Box(spacing=12, halign=Gtk.Align.CENTER, margin_bottom=12)
        box.append(actions)
        annuler = Gtk.Button(label="Annuler")
        annuler.connect("clicked", lambda *_: self.close())
        actions.append(annuler)
        self.lier = Gtk.Button(label="Relier mon Dot")
        self.lier.add_css_class("suggested-action")
        self.lier.connect("clicked", self.confirmer)
        actions.append(self.lier)
        self.vue.load_uri("https://chatgpt.com/auth/login")

    def confirmer(self, _):
        uri = urlsplit(self.vue.get_uri() or "")
        if uri.scheme != "https" or uri.netloc != "chatgpt.com":
            self.etat.set_text("Termine la connexion sur chatgpt.com avant de continuer.")
            return
        self.lier.set_sensitive(False)
        self.etat.set_text("Vérification de la connexion…")
        # Only the authenticated ChatGPT origin can return the dedicated sign-in.
        self.vue.call_async_javascript_function("""
            if (location.origin !== 'https://chatgpt.com') return '';
            const r = await fetch('/api/auth/session', {redirect:'error', cache:'no-store'});
            if (!r.ok) return '';
            const s = await r.json();
            return JSON.stringify({access_token:s.accessToken, session_token:s.sessionToken});
        """, -1, None, "jasette-dots", None, None, self.termine)

    def termine(self, vue, result):
        try:
            value = vue.call_async_javascript_function_finish(result)
            session = json.loads(value.to_string())
            if not all(isinstance(session.get(k), str) and session[k] for k in ("access_token", "session_token")):
                raise ValueError()
        except Exception:
            self.lier.set_sensitive(True)
            self.etat.set_text("Session renouvelable indisponible. Vérifie ta connexion à ChatGPT.")
            return
        print(json.dumps({"session": session}), flush=True)
        self.close()

if __name__ == "__main__":
    cible = os.environ.get("JASETTE_DOTS_SERVER", "")
    if not cible or sys.stdout.isatty() or sys.argv[1:] != ["--dots"]:
        sys.exit(1)
    app = Gtk.Application(application_id="ca.jasette.Dots", flags=Gio.ApplicationFlags.NON_UNIQUE)
    app.connect("activate", lambda a: Connexion(a, cible).present())
    sys.exit(app.run([]))
