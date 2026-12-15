// The « inline-reply » action of the freedesktop notifications, as on KDE:
// GNOME Shell announces it and shows a text field under the buttons. What is
// written goes back to the app that sent the notification, through the
// NotificationReplied signal. Nothing is kept, nothing leaves the session bus.

import Clutter from 'gi://Clutter';
import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import St from 'gi://St';

import {Extension, InjectionManager} from 'resource:///org/gnome/shell/extensions/extension.js';
import * as Main from 'resource:///org/gnome/shell/ui/main.js';
import * as MessageList from 'resource:///org/gnome/shell/ui/messageList.js';
import {NotificationDestroyedReason} from 'resource:///org/gnome/shell/ui/messageTray.js';

const ACTION = 'inline-reply';

export default class ReponseJasette extends Extension {
    enable() {
        this._injections = new InjectionManager();
        this._demandes = new Map(); // the action's temporary label -> the field's texts and draft
        this._serie = 0;
        this._fleche = new Gio.FileIcon({file: this.dir.get_child('fleche-symbolic.svg')});
        this._champActif = null;
        this._demon = Main.notificationDaemon._fdoNotificationDaemon;
        const ext = this;
        const demon = Object.getPrototypeOf(this._demon);

        this._injections.overrideMethod(demon, 'GetCapabilities', original => function () {
            return [...original.call(this), ACTION];
        });

        // The action goes through the shell under a label of its own, which
        // _addAction (below) recognizes when the bubble is built.
        this._injections.overrideMethod(demon, 'NotifyAsync', original => function (params, invocation) {
            const actions = params[5];
            const hints = params[6];
            for (let i = 0; i < actions.length - 1; i += 2) {
                if (actions[i] !== ACTION)
                    continue;
                const cle = `${ACTION}:${ext._serie++}`;
                const indice = hints['x-kde-reply-placeholder-text'];
                ext._demandes.set(cle, {
                    indice: indice instanceof GLib.Variant ? indice.deepUnpack() : `${actions[i + 1]}…`,
                    envoyer: actions[i + 1],
                    brouillon: '',
                    champs: new Set(),
                });
                actions[i + 1] = cle;
            }
            return original.call(this, params, invocation);
        });

        this._injections.overrideMethod(MessageList.NotificationMessage.prototype, '_addAction', original => function (action) {
            const demande = ext._demandes.get(action.label);
            if (demande)
                ext._poserChamp(this, action, demande);
            else
                original.call(this, action);
        });

        // A bubble one can answer shows its buttons and its field right away,
        // not only under the pointer.
        this._injections.overrideMethod(Object.getPrototypeOf(Main.messageTray), '_updateShowingNotification', original => function () {
            if (this._notification.actions.some(a => ext._demandes.has(a.label)))
                this._expandBanner(true);
            original.call(this);
        });

        // While someone is writing, the bubble stays, wherever the pointer is.
        this._injections.overrideMethod(Object.getPrototypeOf(Main.messageTray), '_onNotificationLeftTimeout', original => function () {
            if (ext._champActif && this._bannerBin.contains(ext._champActif)) {
                this._notificationLeftTimeoutId = 0;
                return;
            }
            original.call(this);
        });
    }

    disable() {
        this._injections.clear();
        this._injections = null;
        this._demandes = null;
        this._champActif = null;
        this._demon = null;
        this._fleche = null;
    }

    _poserChamp(message, action, demande) {
        // The buttons' row, created by the shell with the first button: the
        // field goes under it.
        if (!message._buttonBox) {
            message._buttonBox = new St.BoxLayout({x_expand: true, style_class: 'notification-buttons-bin'});
            global.focus_manager.add_group(message._buttonBox);
        } else {
            message._actionBin.child = null;
        }
        const zone = new St.BoxLayout({
            style_class: 'jasette-reponse-zone',
            orientation: Clutter.Orientation.VERTICAL,
            x_expand: true,
        });
        zone.add_child(message._buttonBox);

        // Not focusable on its own: the shell gives the keyboard to the first
        // focusable widget of a hovered bubble, and what is typed for another
        // window would land here, and be sent. Only a click starts writing.
        const champ = new St.Entry({
            style_class: 'jasette-reponse-champ',
            hint_text: demande.indice,
            text: demande.brouillon,
            can_focus: false,
            track_hover: true,
            x_expand: true,
        });
        const envoyer = new St.Button({
            style_class: 'jasette-reponse-envoyer',
            child: new St.Icon({gicon: this._fleche, icon_size: 20}),
            accessible_name: demande.envoyer,
            y_align: Clutter.ActorAlign.CENTER,
        });
        const rangee = new St.BoxLayout({style_class: 'jasette-reponse-rangee', x_expand: true});
        rangee.add_child(champ);
        rangee.add_child(envoyer);
        zone.add_child(rangee);
        message.setActionArea(zone);
        message._actions.set(action, rangee);

        const texte = champ.clutter_text;
        // The bubble and the message list each have their own field: the draft
        // is the same in both.
        demande.champs.add(champ);
        texte.connect('text-changed', () => {
            if (!demande.champs.has(champ) || demande.brouillon === texte.text)
                return;
            demande.brouillon = texte.text;
            for (const autre of demande.champs) {
                if (autre !== champ)
                    autre.text = demande.brouillon;
            }
        });
        texte.connect('key-focus-in', () => {
            this._champActif = champ;
        });
        texte.connect('key-focus-out', () => this._quitter(champ));
        champ.connect('destroy', () => {
            demande.champs.delete(champ);
            if (this._champActif === champ)
                this._champActif = null;
        });
        // Backspace on an empty field would close the message (Message's own key).
        champ.connect('key-press-event', (_a, event) =>
            [Clutter.KEY_BackSpace, Clutter.KEY_Delete, Clutter.KEY_KP_Delete].includes(event.get_key_symbol())
                ? Clutter.EVENT_STOP : Clutter.EVENT_PROPAGATE);
        const partir = () => this._envoyer(message.notification, texte.text.trim(), action.label);
        texte.connect('activate', partir);
        envoyer.connect('clicked', partir);
    }

    _quitter(champ) {
        if (this._champActif !== champ)
            return;
        this._champActif = null;
        const tray = Main.messageTray;
        if (tray._banner?.contains(champ) && !tray._bannerBin.hover) {
            tray._pointerInNotification = false;
            tray._updateNotificationTimeout(0);
            tray._updateState();
        }
    }

    _envoyer(notification, texte, cle) {
        if (!texte || !notification || !this._demon)
            return;
        for (const [id, n] of this._demon._notifications) {
            if (n !== notification)
                continue;
            this._demon._dbusImpl.emit_signal('NotificationReplied', GLib.Variant.new('(us)', [id, texte]));
            this._demandes.delete(cle);
            if (!notification.resident)
                notification.destroy(NotificationDestroyedReason.DISMISSED);
            return;
        }
    }
}
