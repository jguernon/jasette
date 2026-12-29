#!/usr/bin/env python3
"""Desktop video viewer for the Dot's official cloud computer."""
import os
import sys
from pathlib import Path

from PyQt6.QtCore import QStandardPaths, QTimer, QUrl, Qt
from PyQt6.QtNetwork import QLocalServer, QLocalSocket
from PyQt6.QtWidgets import QApplication, QLabel, QMainWindow, QToolBar, QStackedLayout, QWidget, QVBoxLayout, QProgressBar
from PyQt6.QtWebEngineCore import QWebEnginePage, QWebEngineProfile, QWebEngineSettings, QWebEngineScript
from PyQt6.QtWebEngineWidgets import QWebEngineView

HOME = "https://chatgpt.com/dots/home"
NAV = (Path(__file__).parent / "dots" / "navigation-dots.js").read_text(encoding="utf-8")


class Page(QWebEnginePage):
    def javaScriptConsoleMessage(self, *args):
        pass

    def acceptNavigationRequest(self, url, kind, main):
        return not main or url.scheme() == "https"


class Viewer(QMainWindow):
    def __init__(self, profile):
        super().__init__()
        self.resize(1120, 850)
        self.setWindowTitle("Jasette — Ordinateur du Dot")
        self.web = QWebEngineView(self)
        self.page = Page(profile, self.web)
        self.web.setPage(self.page)
        container = QWidget()
        self.setCentralWidget(container)
        self.layers = QStackedLayout(container)
        self.layers.setStackingMode(QStackedLayout.StackingMode.StackAll)
        self.layers.addWidget(self.web)
        # Keep the web view laid out behind an opaque panel. Hiding the
        # WebEngine view itself can throttle navigation and video startup.
        self.cover = QWidget()
        self.cover.setAutoFillBackground(True)
        column = QVBoxLayout(self.cover)
        column.setSpacing(14)
        column.addStretch()
        label = QLabel("Chargement…")
        label.setStyleSheet("font-size: 17px; font-weight: 500")
        column.addWidget(label, 0, Qt.AlignmentFlag.AlignHCenter)
        progress = QProgressBar()
        progress.setRange(0, 0)
        progress.setTextVisible(False)
        progress.setFixedSize(170, 4)
        column.addWidget(progress, 0, Qt.AlignmentFlag.AlignHCenter)
        column.addStretch()
        self.layers.addWidget(self.cover)
        self.layers.setCurrentWidget(self.cover)
        settings = self.page.settings()
        settings.setAttribute(QWebEngineSettings.WebAttribute.PlaybackRequiresUserGesture, False)
        settings.setAttribute(QWebEngineSettings.WebAttribute.LocalContentCanAccessFileUrls, False)
        settings.setAttribute(QWebEngineSettings.WebAttribute.JavascriptCanOpenWindows, False)
        self.page.permissionRequested.connect(lambda request: request.deny())
        bar = QToolBar()
        bar.setMovable(False)
        self.addToolBar(bar)
        bar.addAction("Retour", self.web.back)
        bar.addAction("Ordinateur du Dot", lambda: self.web.load(QUrl(HOME)))
        bar.addAction("Actualiser", self.web.reload)
        self.manual = bar.addAction("Afficher ChatGPT", self.manual_view)
        bar.addSeparator()
        self.host = QLabel()
        self.host.setTextFormat(Qt.TextFormat.PlainText)
        bar.addWidget(self.host)
        self.epoch = 0
        self.page.urlChanged.connect(self.changed)
        self.web.loadStarted.connect(self.loading)
        self.web.loadFinished.connect(self.loaded)
        self.web.load(QUrl(HOME))

    def loading(self):
        self.epoch += 1
        epoch = self.epoch
        QTimer.singleShot(45000, lambda: self.reveal(epoch))

    def loaded(self, ok):
        if ok:
            self.changed(self.page.url())
        elif not self.web.isVisible() or not self.page.isLoading():
            self.manual_view()

    def manual_view(self):
        self.epoch += 1
        self.reveal(self.epoch)
        self.statusBar().clearMessage()

    def reveal(self, epoch):
        if self.epoch == epoch:
            self.manual.setVisible(False)
            self.web.setFocusPolicy(Qt.FocusPolicy.StrongFocus)
            self.cover.hide()
            self.layers.setCurrentWidget(self.web)

    def changed(self, url):
        self.host.setText("  " + url.host())
        if url.host() == "chatgpt.com" and url.path().startswith("/dots"):
            self.statusBar().clearMessage()
            self.epoch += 1
            self.cover.show()
            self.layers.setCurrentWidget(self.cover)
            self.cover.raise_()
            self.web.setFocusPolicy(Qt.FocusPolicy.NoFocus)
            self.manual.setVisible(True)
            epoch = self.epoch
            QTimer.singleShot(45000, lambda: self.reveal(epoch))
            if not self.page.isLoading():
                self.search(epoch, 0, 0)
        else:
            self.epoch += 1
            self.reveal(self.epoch)
            self.statusBar().showMessage("Après la connexion, appuie sur « Ordinateur du Dot ».")

    def search(self, epoch, step, count):
        if self.epoch != epoch:
            return
        if count >= 40:
            self.reveal(epoch)
            self.statusBar().showMessage("Dans le profil du Dot, ouvre Appareils puis Voir.")
            return

        def result(value):
            if self.epoch != epoch:
                return
            if value == -1:
                self.manual_view()
                return
            nxt = max(step, value) if isinstance(value, int) else step
            if nxt == 4:
                # Let Chromium paint the resized computer before uncovering it.
                QTimer.singleShot(300, lambda: self.reveal(epoch))
                self.statusBar().clearMessage()
            else:
                QTimer.singleShot(1000, lambda: self.search(epoch, nxt, count + 1))

        script = """(() => {
            if (document.querySelector('input[type=password],#challenge-running,#challenge-stage,iframe[src*="challenges.cloudflare.com"]') ||
                /^(Just a moment|Un instant)/i.test(document.title) ||
                [...document.querySelectorAll('button,a')].some(el => el.getClientRects().length &&
                    /^(Log in|Sign in|Se connecter|Connexion)$/i.test(el.innerText.trim()))) return -1;
            return (""" + NAV + ")('browser',''," + str(step) + ");})()"
        self.page.runJavaScript(script,
                                QWebEngineScript.ScriptWorldId.ApplicationWorld.value, result)

    def closeEvent(self, event):
        self.epoch += 1
        super().closeEvent(event)


def main():
    os.umask(0o077)
    app = QApplication(["jasette-ordinateur"])
    app.setApplicationName("Jasette-Dots")
    app.setDesktopFileName("jasette")
    socket = QStandardPaths.writableLocation(QStandardPaths.StandardLocation.RuntimeLocation) + "/jasette-dot-view"
    server = QLocalServer()
    server.setSocketOptions(QLocalServer.SocketOption.UserAccessOption)
    if not server.listen(socket):
        client = QLocalSocket()
        client.connectToServer(socket)
        if client.waitForConnected(1000):
            client.disconnectFromServer()
            return 0
        QLocalServer.removeServer(socket)
        if not server.listen(socket):
            return 1
    profile = QWebEngineProfile("ordinateur-dot", app)
    win = Viewer(profile)

    def present():
        if server.hasPendingConnections():
            server.nextPendingConnection().deleteLater()
        # Reopen the viewer if the previous computer panel was closed.
        if win.page.url().host() == "chatgpt.com" and win.page.url().path().startswith("/dots"):
            win.changed(win.page.url())
        win.showNormal()
        win.raise_()
        win.activateWindow()

    server.newConnection.connect(present)
    win.show()
    return app.exec()


if __name__ == "__main__":
    sys.exit(main())
