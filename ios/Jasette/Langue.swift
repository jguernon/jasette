// Jasette iOS — the UI language, like `t()` on desktop and Android:
// texts are written in French in the code, and [t] returns their
// English translation when the UI is in English. By default
// (« auto »), the phone's language.

import Foundation
import Observation

@Observable
final class Langue {
    static let partagee = Langue()
    private static let cle = "langue"

    /// « auto », « fr » or « en ».
    var choix: String {
        didSet { UserDefaults.standard.set(choix, forKey: Langue.cle) }
    }

    private init() {
        let c = UserDefaults.standard.string(forKey: Langue.cle) ?? "auto"
        choix = ["auto", "fr", "en"].contains(c) ? c : "auto"
    }

    static var telephoneFrancais: Bool {
        (Locale.preferredLanguages.first ?? "").hasPrefix("fr")
    }

    var anglais: Bool {
        switch choix {
        case "fr": return false
        case "en": return true
        default: return !Langue.telephoneFrancais
        }
    }
}

/// The text [fr] in the UI language.
func t(_ fr: String) -> String {
    Langue.partagee.anglais ? (ANGLAIS[fr] ?? fr) : fr
}

// The texts taken from Android (Langue.kt) when they exist.
private let ANGLAIS: [String: String] = [
    // Pairing and connection (Serveur.kt).
    "Serveur Jasette": "Jasette server",
    "Utiliser mon serveur Jasette": "Use my Jasette server",
    "Adresse du serveur": "Server address",
    "Code de jumelage": "Pairing code",
    "Nom de cet appareil": "Name of this device",
    "Sur un appareil déjà jumelé : Réglages > Serveur Jasette > Jumeler un appareil (ou, sur le serveur : jasette-serveur --jumeler). Entre ici son adresse et le code affiché.":
        "On a device that's already paired: Settings > Jasette server > Pair a device (or, on the server: jasette-serveur --jumeler). Enter its address and the code shown here.",
    "Continuer": "Continue",
    "Le serveur": "Does the server",
    "affiche-t-il ce code de vérification ?": "show this verification code?",
    "Oui, jumeler": "Yes, pair",
    "Non, annuler": "No, cancel",
    "Jumelage annulé : les codes ne correspondaient pas.": "Pairing cancelled: the codes did not match.",
    "adresse vide": "empty address",
    "adresse invalide": "invalid address",
    "port invalide": "invalid port",
    "ce n'est pas un serveur Jasette": "this is not a Jasette server",
    "connexion fermée": "connection closed",
    "connexion perdue": "connection lost",
    "délai dépassé": "timed out",
    "pas de certificat": "no certificate",
    "le certificat du serveur a changé : connexion refusée. S'il a été réinstallé, jumelle de nouveau.":
        "the server's certificate has changed: connection refused. If it was reinstalled, pair again.",
    "le code de jumelage a 6 chiffres": "the pairing code has 6 digits",
    "le serveur n'a pas prouvé qu'il connaissait le code": "the server did not prove it knew the code",
    "réponse inattendue du serveur": "unexpected answer from the server",
    "serveur injoignable": "server unreachable",
    "appareil inconnu ou révoqué : jumelez-le de nouveau": "unknown or revoked device: pair it again",
    "code de jumelage invalide ou expiré": "invalid or expired pairing code",
    "Connexion…": "Connecting…",
    "Reconnexion…": "Reconnecting…",
    "Connecté à ton serveur Jasette": "Connected to your Jasette server",
    "Hors ligne": "Offline",
    "Version limitée (alpha) : client d'un Serveur Jasette, sans notifications push ni connexion des services.":
        "Limited version (alpha): a client for a Jasette Server, without push notifications or service sign-in.",

    // The list.
    "Tout": "All",
    "Groupes": "Groups",
    "Aucune conversation": "No conversations",
    "Chargement des conversations…": "Loading conversations…",
    "Aucun service n'est connecté sur ton serveur Jasette. Connecte-les sur le serveur.":
        "No service is connected on your Jasette server. Connect them on the server.",
    "Hier": "Yesterday",
    // Deadlines (§10 bis): the ✨ on the avatar.
    "Échéance proche": "Deadline soon",
    "Échéance passée": "Deadline passed",
    "Épinglée": "Pinned",

    // The thread.
    "Message": "Message",
    "Envoyer": "Send",
    "Envoi…": "Sending…",
    "Échec": "Failed",
    "Messages plus anciens": "Older messages",
    "Lecture seule": "Read only",
    // Snapchat, experimental (Snapchat.swift).
    "Expérimental": "Experimental",
    "Snapchat a bloqué l'accès : Jasette s'est arrêté.": "Snapchat blocked access: Jasette stopped.",
    "Snapchat demande de vous reconnecter.": "Snapchat asks you to log in again.",
    "Snapchat est indisponible.": "Snapchat is unavailable.",
    "Node.js manquant": "Node.js missing",
    "module Snapchat introuvable": "Snapchat helper missing",
    "téléchargement de Snapchat Web impossible": "Snapchat Web download failed",
    "Snapchat Web a changé (mise à jour de Jasette requise)": "Snapchat Web changed (Jasette update needed)",
    "Snapchat Web incomplet": "Snapchat Web incomplete",
    "déjà ouvert ailleurs": "already open elsewhere",
    "Reconnectez-vous dans Jasette sur l'ordinateur.": "Log in again from Jasette on the computer.",
    "Se connecte dans Jasette sur l'ordinateur (avertissement, puis web.snapchat.com) ; ce téléphone passe par le serveur.": "Logs in from Jasette on the computer (warning, then web.snapchat.com); this phone goes through the server.",
    "bloqué": "locked",
    "à reconnecter": "log in again",
    "indisponible": "unavailable",
    "Image non reçue · Réessayer": "Image not received · Retry",
    "📷 Photo": "📷 Photo",
    "📎 Pièce jointe": "📎 Attachment",
    "Aujourd'hui": "Today",
    "Moi": "Me",

    // Settings.
    "Réglages": "Settings",
    "OK": "OK",
    "Fermer": "Close",
    "Votre serveur": "Your server",
    "Adresse": "Address",
    "Cet appareil": "This device",
    "État": "Status",
    "Services": "Services",
    "Les services se connectent et se déconnectent sur le serveur.":
        "Services are connected and disconnected on the server.",
    "Langue": "Language",
    "Automatique": "Automatic",
    "À propos": "About",
    "Version": "Version",
    "Déconnecter": "Sign out",
    "Ne plus utiliser ce serveur ?": "Stop using this server?",
    "Cet appareil se débranchera du serveur Jasette. Tes services restent connectés sur le serveur ; pour revenir, il faudra jumeler de nouveau avec un nouveau code.":
        "This device will disconnect from the Jasette server. Your services stay connected on the server; to come back, you will need to pair again with a new code.",
    "Annuler": "Cancel",
    "prêt": "ready",
    "connexion": "connecting",
    "non connecté": "not connected",
    "association": "pairing",
    "reconnexion": "reconnecting",
    "téléphone hors ligne": "phone offline",

    // Extra servers.
    "Autres serveurs": "Other servers",
    "Ajouter un serveur": "Add a server",
    "Utiliser ce serveur pour :": "Use this server for:",
    "Retirer ce serveur": "Remove this server",
    "Retirer ce serveur ?": "Remove this server?",
    "Ce serveur n'offre aucun service.": "This server offers no service.",
    "En attente de la première connexion…": "Waiting for the first connection…",
    "Ce serveur est déjà jumelé.": "This server is already paired.",
    "Connecté": "Connected",
    "via": "via",
    "cet appareil l'oubliera ; ses services reviendront au serveur principal s'il les offre.":
        "this device will forget it; its services go back to the main server if it offers them.",
    "Chaque service passe par un seul serveur. Les marques (épinglées, archives…) restent sur le serveur principal.":
        "Each service goes through one server only. Marks (pinned, archives…) stay on the main server.",
    "Impossible d'enregistrer ce serveur dans le trousseau.": "Could not save this server in the Keychain.",
    "Les notifications push et la connexion des services viendront dans une prochaine version. Jasette se met à jour quand l'app est ouverte.":
        "Push notifications and service sign-in will come in a later version. Jasette refreshes while the app is open.",

    // Bridge service messages (§5.14).
    "🚫 Message retiré": "🚫 Message removed",
    "📞 Appel": "📞 Call",
    "Historique effacé": "History cleared",
    "🔐 Le numéro de sécurité de cette personne a changé": "🔐 This person's safety number has changed",
    "⚠ Un message n'a pas pu être déchiffré : vérifie dans Signal sur le téléphone":
        "⚠ A message couldn't be decrypted: check in Signal on the phone",

    // Messages: edit, remove, react (pont-irc/SALONS.md §7).
    "(modifié)": "(edited)",
    "Copier": "Copy",
    "Modifier": "Edit",
    "Modifier le message": "Edit message",
    "Enregistrer": "Save",
    "Retirer": "Remove",
    "Retirer ce message ?": "Remove this message?",
    "Retirer pour tout le monde": "Remove for everyone",
    "Réagir": "React",
    // Replies (§5.1 bis, Citation.swift) and saving an image.
    "Répondre": "Reply",
    "Répondre à %s": "Replying to %s",
    "Annuler la réponse": "Cancel reply",
    "vous-même": "yourself",
    "Tu t'es répondu": "You replied to yourself",
    "Tu as répondu à": "You replied to",
    "t'a répondu": "replied to you",
    "a répondu à": "replied to",
    "a répondu": "replied",
    "Tu as répondu": "You replied",
    "s'est répondu": "replied to themself",
    "Réponse": "Reply",
    "Image enregistrée dans Photos": "Image saved to Photos",
    "Impossible d'enregistrer l'image": "Couldn't save the image",
    "🔒 Message chiffré illisible (clé manquante)": "🔒 Encrypted message, unreadable (missing key)",
    "🔒 message chiffré (OMEMO non pris en charge)": "🔒 encrypted message (OMEMO not supported)",

    // Channels: « Découvrir » and the directory's error codes.
    "Découvrir": "Discover",
    "Découvrir des salons": "Discover channels",
    "Serveur": "Server",
    "Chercher un salon": "Search channels",
    "Aucun salon trouvé.": "No channels found.",
    "Plus": "More",
    "Salons": "Channels",
    "Liste partielle : le serveur n'a pas tout envoyé.": "Partial list: the server did not send everything.",
    "Rejoindre": "Join",
    "Rejoindre par nom": "Join by name",
    "Rejoindre par nom ou lien": "Join by name or link",
    "Rejoindre un groupe": "Join a group",
    "Lien d'invitation": "Invite link",
    "@nom ou lien t.me/…": "@name or t.me/… link",
    "Lien d'invitation (chat.whatsapp.com/…)": "Invite link (chat.whatsapp.com/…)",
    "Tape un nom pour chercher des canaux et groupes publics.": "Type a name to search public channels and groups.",
    "WhatsApp n'a pas d'annuaire : colle le lien d'invitation d'un groupe ou d'une communauté.": "WhatsApp has no directory: paste the invite link of a group or community.",
    "%s demande d'attendre %d s.": "%s asks to wait %d s.",
    "Demande envoyée : un administrateur doit l'accepter.": "Request sent: an administrator has to accept it.",
    "Ce lien d'invitation est expiré ou invalide.": "This invite link has expired or is invalid.",
    "Rejoint": "Joined",
    "Ouvrir": "Open",
    "Nom du salon": "Channel name",
    "Clé du salon": "Channel key",
    "Clé": "Key",
    "clé requise": "key required",
    "sur invitation": "invite only",
    "Quitter le salon": "Leave channel",
    "Ce salon est introuvable.": "This channel can't be found.",
    "Ce salon est sur invitation seulement.": "This channel is invite only.",
    "Tu es banni de ce salon.": "You are banned from this channel.",
    "Ce réseau exige un pseudo enregistré (identifie-toi auprès de NickServ).":
        "This network requires a registered nick (identify with NickServ).",
    "Ce salon demande une clé (mot de passe).": "This channel needs a key (password).",
    "Ce salon est complet.": "This channel is full.",
    "Limite atteinte : trop de salons ou trop de demandes. Réessaie plus tard.":
        "Limit reached: too many channels or too many requests. Try again later.",
    "Ce serveur n'est pas connecté.": "This server is not connected.",
    "Refusé par le serveur.": "Refused by the server.",
    "Ce service n'a pas de salons publics.": "This service has no public channels.",
    "Erreur inconnue.": "Unknown error.",

    // Connecting a service from the phone.
    "Les services se connectent et se déconnectent sur le serveur. IRC, Matrix, Mastodon, XMPP, Zulip et GroupMe peuvent aussi se connecter d'ici.":
        "Services are connected and disconnected on the server. IRC, Matrix, Mastodon, XMPP, Zulip and GroupMe can also be connected from here.",
    "Le mot de passe ne fait que passer : il est envoyé à ton serveur Jasette, qui le transmet au service. Rien n'est gardé sur cet appareil.":
        "The password only passes through: it is sent to your Jasette server, which hands it to the service. Nothing is kept on this device.",
    "Connectez-vous depuis Jasette sur ordinateur : la connexion à ce service passe par une fenêtre de connexion.":
        "Connect from Jasette on a computer: signing in to this service goes through a login window.",
    "Connexion refusée.": "Sign-in refused.",
    "Se connecter": "Sign in",
    "Mot de passe": "Password",
    "Réseaux": "Networks",
    "Réseau": "Network",
    "Aucun réseau.": "No networks.",
    "Ajouter un réseau": "Add a network",
    "Ajouter ce réseau": "Add this network",
    "Autre": "Other",
    "Serveur (irc.example.org)": "Server (irc.example.org)",
    "Port": "Port",
    "Mot de passe du serveur (facultatif)": "Server password (optional)",
    "Pseudo": "Nickname",
    "Pseudo de rechange (facultatif)": "Alternate nickname (optional)",
    "Compte SASL / NickServ (facultatif)": "SASL / NickServ account (optional)",
    "Mot de passe SASL (facultatif)": "SASL password (optional)",
    "Retirer ce réseau ?": "Remove this network?",
    "Jasette quittera ce réseau et oubliera ses conversations.": "Jasette will quit this network and forget its conversations.",
    "connecté": "connected",
    "déconnecté": "disconnected",
    "erreur": "error",
    "Serveur d'accueil (matrix.org)": "Homeserver (matrix.org)",
    "Utilisateur (@moi:matrix.org)": "User (@me:matrix.org)",
    "La connexion unique (SSO) se fait depuis Jasette sur ordinateur.": "Single sign-on (SSO) is done from Jasette on a computer.",
    "Saisir la clé de récupération": "Enter the recovery key",
    "Sans elle, les anciens messages chiffrés restent illisibles. Elle se trouve dans Element : Paramètres › Sécurité (« clé de sécurité »).":
        "Without it, older encrypted messages stay unreadable. It is in Element: Settings › Security (\"security key\").",
    "Clé de récupération": "Recovery key",
    "Valider la clé": "Check the key",
    "Clé refusée.": "Key refused.",
    "Clé acceptée : les messages chiffrés se déchiffrent.": "Key accepted: encrypted messages are being decrypted.",
    "Instance (mastodon.social)": "Instance (mastodon.social)",
    "Connecte-toi sur ton instance et autorise Jasette, puis copie le code affiché et colle-le ici.":
        "Sign in on your instance and authorize Jasette, then copy the code shown and paste it here.",
    "Ouvrir la page d'autorisation": "Open the authorization page",
    "Code d'autorisation": "Authorization code",
    "Valider le code": "Submit the code",
    "Adresse XMPP (moi@example.org)": "XMPP address (me@example.org)",
    "Serveur:port (facultatif)": "Server:port (optional)",
    "Adresse du serveur (https://chat.example.org)": "Server address (https://chat.example.org)",
    "Courriel": "Email",
    "Avec": "With",
    "Clé API": "API key",
    "La clé API : dans Zulip, Paramètres personnels › Compte et confidentialité › Clé API.":
        "The API key: in Zulip, Personal settings › Account & privacy › API key.",
    "Jeton d'accès (dev.groupme.com)": "Access token (dev.groupme.com)",
    "Se connecter avec ce jeton": "Sign in with this token",
    "Ou colle le jeton d'accès affiché sur dev.groupme.com (« Access Token »).":
        "Or paste the access token shown on dev.groupme.com (\"Access Token\").",
    // Classification and tabs (Marques.swift, GroupesAuto.swift, ListeView, MenuConversation, ClassementReglages).
    " : ": ": ",
    "1 an": "1 year",
    "1 conversation plus ancienne cachée": "1 older conversation hidden",
    "6 mois": "6 months",
    "Afficher": "Show",
    "Ajouter au Head": "Add to Head",
    "Ajouter aux favoris": "Add to favorites",
    "Archiver": "Archive",
    "Archives": "Archive",
    "Archivée par le service : désarchive-la dans son app.": "Archived by the service: unarchive it in its app.",
    "Argent": "Money",
    "Aucun favori : ajoutez-en par un appui long sur une conversation.": "No favorites yet: long-press a conversation to add some.",
    "Aucune conversation archivée": "No archived conversations",
    "Aucune conversation dans ce groupe": "No conversations in this group",
    "Aucune conversation marquée comme spam. « Marquer comme spam » est dans le menu d'une conversation, sous « Classer… ».": "No conversation marked as spam. “Mark as spam” is in a conversation's menu, under “Classify…”.",
    "Avis": "Notices",
    "Boîte de réception": "Inbox",
    "Cacher les conversations plus anciennes de la boîte de réception": "Hide older conversations from the inbox",
    "Canaux": "Channels",
    "Ce n'est pas de l'argent": "Not about money",
    "Ce n'est pas du spam": "Not spam",
    "Ce n'est pas un avis": "Not a notice",
    "Ce n'est pas un code": "Not a code",
    "Ce n'est pas un rendez-vous": "Not an appointment",
    "Ce n'est pas une promo": "Not a promotion",
    "Ces conversations ne seront plus listées ici. Elles reviennent si la personne réécrit. Rien n'est supprimé chez le service.": "These conversations will no longer be listed here. They come back if the person writes again. Nothing is deleted at the service.",
    "Chargement des archives…": "Loading archive…",
    "Classer…": "Classify…",
    "Codes": "Codes",
    "Codes de vérification": "Verification codes",
    "Conversations": "Conversations",
    "Copié": "Copied",
    "Dans la boîte de réception": "In the inbox",
    "Descendre": "Move down",
    "Désarchiver": "Unarchive",
    "Désépingler": "Unpin",
    "Elle quitte la boîte de réception, ne notifie plus et va dans Réglages > Spam.": "It leaves the inbox, stops notifying and moves to Settings > Spam.",
    "Favoris": "Favorites",
    "Inbox": "Inbox",
    "Jasette range les expéditeurs automatiques dans une seule rangée, sur cet appareil, sans rien envoyer ailleurs. Les contacts, les favoris, les épinglées, les groupes et les conversations où vous avez écrit ne sont jamais regroupés.": "Jasette puts automated senders into a single row, on this device, without sending anything anywhere. Contacts, favorites, pinned conversations, groups and conversations you wrote in are never grouped.",
    "La poubelle est vide. « Effacer » est dans le menu d'une conversation, ou par un glissement (Réglages > Conversations).": "The trash is empty. « Delete » is in a conversation's menu, or a swipe (Settings > Conversations).",
    "Marquer comme spam": "Mark as spam",
    "Marquer comme spam et envoyer STOP": "Mark as spam and send STOP",
    "Monter": "Move up",
    "Ne pas regrouper": "Don't group",
    "Pas du spam": "Not spam",
    "Poubelle": "Trash",
    "Promotions": "Promotions",
    "Reclasser…": "Reclassify…",
    "Regrouper automatiquement": "Group automatically",
    "Remettre": "Put back",
    "Rendez-vous": "Appointments",
    "Retirer des favoris": "Remove from favorites",
    "Retirer du Head": "Remove from Head",
    "Retour": "Back",
    "Rien n'est supprimé chez le service. Une conversation revient si la personne réécrit (pour bloquer pour de bon : Spam).": "Nothing is deleted at the service. A conversation comes back if the person writes again (to block for good: Spam).",
    "Sans nom": "Unnamed",
    "Selon leur dernier message. Les épinglées et les non lues restent ; Favoris, Archives et la recherche les montrent toujours.": "Based on their last message. Pinned and unread ones stay; Favorites, Archives and search always show them.",
    "Spam": "Spam",
    "Supprimer": "Delete",
    "Tout afficher": "Show all",
    "Tout marquer comme lu": "Mark all as read",
    "Vider": "Empty",
    "Vider la poubelle ?": "Empty the trash?",
    "confirmations, rappels": "confirmations, reminders",
    "conversations plus anciennes cachées": "older conversations hidden",
    "jours": "days",
    "livraisons, factures, alertes": "deliveries, bills, alerts",
    "virements, dépôts, achats, solde, paie": "transfers, deposits, purchases, balance, pay",
    "Épingler en haut": "Pin to top",
]

/// The friendly preview line (Resume.swift, src/resume.rs): the sentence, « {x} » is what was received or sent.
let resumeVerbes: [(String, String)] = [
    ("Vous avez reçu {x}", "You received {x}"),
    ("Vous avez envoyé {x}", "You sent {x}"),
    ("Vous avez passé {x}", "You made {x}"),
]

/// What was received or sent (« {n} »: a count). Same table as src/resume.rs (a desktop test checks it).
let resumeNoms: [(String, String)] = [
    ("une photo", "a photo"),
    ("{n} photos", "{n} photos"),
    ("une vidéo", "a video"),
    ("{n} vidéos", "{n} videos"),
    ("un GIF", "a GIF"),
    ("un autocollant", "a sticker"),
    ("un message vocal", "a voice message"),
    ("un fichier", "a file"),
    ("{n} fichiers", "{n} files"),
    ("une position", "a location"),
    ("une position en direct", "a live location"),
    ("un contact", "a contact"),
    ("un sondage", "a poll"),
    ("un appel", "a call"),
    ("un appel de groupe", "a group call"),
    ("un snap", "a snap"),
    ("une photo ou une vidéo", "a photo or video"),
    ("une photo éphémère", "a disappearing photo"),
    ("une vidéo éphémère", "a disappearing video"),
    ("un média à vue unique", "a view-once media"),
    ("un message à vue unique", "a view-once message"),
    ("un contenu partagé", "shared content"),
    ("un paiement", "a payment"),
    ("un badge cadeau", "a gift badge"),
    ("un Reel Facebook", "a Facebook Reel"),
    ("une vidéo Facebook", "a Facebook video"),
    ("une publication Facebook", "a Facebook post"),
    ("un Reel Instagram", "an Instagram Reel"),
    ("une publication Instagram", "an Instagram post"),
    ("une story Instagram", "an Instagram story"),
    ("une vidéo YouTube", "a YouTube video"),
    ("un Short YouTube", "a YouTube Short"),
    ("un TikTok", "a TikTok"),
    ("une publication X", "an X post"),
    ("une publication Reddit", "a Reddit post"),
    ("un lien Spotify", "a Spotify link"),
    ("un lieu", "a place"),
    ("un lien", "a link"),
]
