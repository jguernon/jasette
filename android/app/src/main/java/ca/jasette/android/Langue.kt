package ca.jasette.android

import android.content.Context
import android.content.res.Resources
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/**
 * The UI language, like the desktop's `t()` (src/main.rs): the texts
 * are written in French in the code, and [t] returns their English translation
 * when the UI is in English.
 *
 * By default ("auto"), the phone's language: French if its locale
 * starts with "fr", otherwise English. The choice is Compose state:
 * changing it immediately redraws everything on screen.
 */
object Langue {
    private const val PREFS = "reglages"
    private const val CLE = "langue"
    private var prefs: android.content.SharedPreferences? = null

    /** "auto", "fr" or "en". */
    var choix by mutableStateOf("auto")
        private set

    fun charger(ctx: Context) {
        val p = ctx.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        prefs = p
        choix = p.getString(CLE, "auto")?.takeIf { it in listOf("auto", "fr", "en") } ?: "auto"
    }

    fun choisir(valeur: String) {
        choix = valeur
        prefs?.edit()?.putString(CLE, valeur)?.apply()
    }

    /** Is the phone in French? (its locale, not the app's) */
    fun telephoneFrancais(): Boolean {
        val l = Resources.getSystem().configuration.locales
        return l.size() > 0 && l[0].language.startsWith("fr")
    }

    val anglais: Boolean get() = when (choix) {
        "fr" -> false
        "en" -> true
        else -> !telephoneFrancais()
    }
}

/** The text [fr] in the UI language. */
fun t(fr: String): String = if (!Langue.anglais) fr else ANGLAIS[fr] ?: fr

private val ANGLAIS: Map<String, String> = mapOf(
    // The person's card (ui/FichePersonne.kt).
    "Même personne sur" to "Same person on",
    "Lier une autre conversation…" to "Link another conversation…",
    "Délier" to "Unlink",
    "Est-ce la même personne ?" to "Is this the same person?",
    "Pas la même personne" to "Not the same person",
    "Oui" to "Yes",
    "Utiliser ce nom et cette photo" to "Use this name & picture",
    "Lié à la main" to "Linked by hand",
    "Même numéro" to "Same number",
    "Nom très proche" to "Very similar name",
    "Nom d'un contact du téléphone qui a ce numéro" to "Name of a phone contact with this number",
    "Aucune autre conversation trouvée pour cette personne." to "No other conversation found for this person.",
    "Ici" to "Here",
    // The card's pencil: name and photo chosen by hand (ContactsPerso.kt, ContactsGoogle.kt).
    "Changer le nom et la photo" to "Change name & picture",
    "Changer la photo" to "Change picture",
    "Nom" to "Name",
    "Rétablir" to "Restore",
    "Image illisible" to "Unreadable image",
    "La photo n'a pas pu être envoyée au serveur Jasette" to "The picture couldn't be sent to the Jasette server",
    "Enregistrer aussi dans les Contacts Google" to "Also save in Google Contacts",
    "Sans numéro de téléphone, le nom et la photo restent dans Jasette." to "Without a phone number, the name and picture stay in Jasette.",
    "Accès aux contacts" to "Contacts access",
    "Pour enregistrer ce nom et cette photo dans vos Contacts Google, Jasette doit pouvoir lire et modifier les contacts du téléphone. Il ne change que ce contact-là, et le carnet se synchronise lui-même avec Google." to
        "To save this name and picture in your Google Contacts, Jasette needs to read and edit the phone's contacts. It only changes this contact, and the address book syncs with Google by itself.",
    "Jasette seulement" to "Jasette only",
    "Contacts Google" to "Google Contacts",
    "Mettre à jour le contact « %s » (nom et photo) dans vos Contacts Google ?" to "Update the contact “%s” (name and picture) in your Google Contacts?",
    "Créer le contact « %s » (%n) dans le compte Google %c ?" to "Create the contact “%s” (%n) in the Google account %c?",
    "Enregistré dans Jasette et dans les Contacts Google." to "Saved in Jasette and in Google Contacts.",
    "Les Contacts Google n'ont pas pu être changés : enregistré dans Jasette seulement." to "Google Contacts couldn't be changed: saved in Jasette only.",
    "Cette personne n'a pas de numéro de téléphone : enregistré dans Jasette seulement." to "This person has no phone number: saved in Jasette only.",
    "Aucun compte Google sur ce téléphone : enregistré dans Jasette seulement." to "No Google account on this phone: saved in Jasette only.",
    "Permission refusée : enregistré dans Jasette seulement." to "Permission denied: saved in Jasette only.",
    // « Quoi de neuf ? » (QuoiDeNeuf.kt, Notes.kt, Musique.kt).
    "Quoi de neuf ?" to "What's up?",
    "Quoi de neuf" to "What's up",
    "🎵 La musique remplace ta note pendant que tu écoutes" to "🎵 Music replaces your note while you listen",
    "Aucune note pour l'instant." to "No note yet.",
    "Partage une pensée…" to "Share a thought…",
    "Aucun service compatible connecté." to "No compatible service connected.",
    "caractères restants" to "characters left",
    "Publier" to "Post",
    "publication…" to "posting…",
    "La publication a échoué." to "Posting failed.",
    "Tout" to "All",
    "Publier sur :" to "Post to:",
    "Tous les services compatibles connectés, et ceux à venir" to "All compatible connected services, and future ones",
    "Aucun service compatible connecté (Instagram, Messenger, WhatsApp, Telegram, Bluesky…)." to
        "No compatible service connected (Instagram, Messenger, WhatsApp, Telegram, Bluesky…).",
    "Note, 60 caractères, 24 h" to "Note, 60 characters, 24 h",
    "Remplace « Infos » pendant 24 h" to "Replaces “About” for 24 h",
    "Remplace la bio, 70 caractères" to "Replaces your bio, 70 characters",
    "Remplace la description du profil" to "Replaces your profile description",
    "Statut personnalisé" to "Custom status",
    "Audience Instagram" to "Instagram audience",
    "Abonnés mutuels" to "Mutual followers",
    "Amis proches" to "Close friends",
    "Changer d'avatar" to "Change avatar",
    "Afficher les notes de mes contacts" to "Show my contacts' notes",
    // Contacts' stories (Stories.kt, §5.15).
    "Afficher les stories Facebook et Instagram" to "Show Facebook and Instagram stories",
    "Un cercle autour de l'avatar d'un contact qui a une story ; le toucher l'ouvre dans l'app ou le navigateur." to
        "A ring around the avatar of a contact who has a story; tap it to open it in the app or the browser.",
    "Voir la story" to "View story",
    "Voir la story Instagram" to "View Instagram story",
    "Voir la story Facebook" to "View Facebook story",
    "Pour les stories Facebook, reconnecte Messenger « Avec Facebook »." to "For Facebook stories, reconnect Messenger “With Facebook”.",
    "Les stories Facebook ne sont pas encore réglées sur le serveur (stories-docs.json)." to "Facebook stories aren't set up on the server yet (stories-docs.json).",
    "Les notes Instagram, en petite bulle au-dessus des avatars du Head." to "Instagram notes, in a small bubble above the avatars of the Head.",
    "Partager ce que j'écoute sur Spotify" to "Share what I'm listening to on Spotify",
    "Activé sur" to "On for",
    "L'activer ici le reprend." to "Turning it on here takes it over.",
    "Ta note devient ce que tu écoutes, au plus une fois par 15 minutes. Un seul appareil publie." to
        "Your note becomes what you're listening to, at most once every 15 minutes. Only one device posts.",
    "Pour savoir ce que joue Spotify, Android demande l'accès aux notifications pour Jasette. Jasette n'y lit aucune notification : seulement le titre et l'artiste de Spotify, sur ce téléphone." to
        "To know what Spotify is playing, Android asks for notification access for Jasette. Jasette reads no notifications: only Spotify's title and artist, on this phone.",
    "Autoriser l'accès" to "Allow access",
    "Artiste ou émission" to "Artist or show",
    "Genre" to "Genre",
    "Titre de la chanson" to "Song title",
    "« 🎵 Écoute Daft Punk »" to "“🎵 Listening to Daft Punk”",
    "Le genre est trouvé sur MusicBrainz à partir du nom de l'artiste." to "The genre is looked up on MusicBrainz from the artist's name.",
    "« 🎵 Titre — Artiste »" to "“🎵 Title — Artist”",
    // Settings → Jasette server → MCP connection (Claude and Grok, one token).
    "Connexion MCP" to "MCP connection",
    "Continuité de conversation" to "Conversation continuity",
    "Quand quelqu'un vous écrit, l'assistant retrouve ce qui s'est déjà dit ailleurs (la même personne sur un autre réseau, le même sujet avec quelqu'un d'autre) et l'affiche en haut de la conversation, pour vous seul. « Répondre avec le contexte » prépare un brouillon ; rien n'est envoyé sans vous." to "When someone writes to you, the assistant finds what was already said elsewhere (the same person on another network, the same subject with someone else) and shows it at the top of the conversation, for you only. « Reply with context » prepares a draft; nothing is sent without you.",
    "Clé :" to "Key:",
    "Les messages utiles à l'analyse partent chez Anthropic (API Claude, sans entraînement), avec votre clé et à vos frais. Les analyses et les résumés utilisent Claude Sonnet 5.5, les brouillons Claude Opus 5.5 : environ 2 ¢ par conversation analysée. Chaque appel est noté, sans contenu, dans le fichier journal ia-couts.jsonl du serveur (jasette-serveur -couts donne le total par jour)." to "The messages needed for the analysis go to Anthropic (Claude API, no training), with your key and at your cost. Analyses and summaries use Claude Sonnet 5.5, drafts Claude Opus 5.5: about 2¢ per conversation analyzed. Each call is recorded, without content, in the server's log file ia-couts.jsonl (jasette-serveur -couts gives the total per day).",
    "Les messages utiles à l'analyse partent chez xAI (API Grok), avec votre clé et à vos frais. Les analyses, les résumés et les brouillons utilisent Grok 4.7. Chaque appel est noté, sans contenu, dans le fichier journal ia-couts.jsonl du serveur (jasette-serveur -couts donne le total par jour)." to "The messages needed for the analysis go to xAI (Grok API), with your key and at your cost. Analyses, summaries and drafts use Grok 4.7. Each call is recorded, without content, in the server's log file ia-couts.jsonl (jasette-serveur -couts gives the total per day).",
    "Retirer la clé" to "Remove the key",
    "Désactivée. Choisissez Claude ou Grok, puis collez la clé : le serveur la vérifie, puis la garde pour lui seul." to "Off. Choose Claude or Grok, then paste the key: the server checks it, then keeps it to itself.",
    "La clé Claude commence par sk-ant- (console.anthropic.com)." to "A Claude key starts with sk-ant- (console.anthropic.com).",
    "La clé Grok commence par xai- (console.x.ai)." to "A Grok key starts with xai- (console.x.ai).",
    "Clé de l'API Claude" to "Claude API key",
    "Clé de l'API Grok" to "Grok API key",
    "Désactivée. Choisissez l'assistant, puis collez sa clé : le serveur la vérifie, puis la garde pour lui seul." to "Off. Choose the assistant, then paste its key: the server checks it, then keeps it to itself.",
    "La clé %1${'$'}s commence par %2${'$'}s (%3${'$'}s)." to "A %1${'$'}s key starts with %2${'$'}s (%3${'$'}s).",
    "Clé de l'API %s" to "%s API key",
    "Les messages utiles à l'analyse partent chez OpenAI (API ChatGPT, sans entraînement), avec votre clé et à vos frais. Les analyses et les résumés utilisent GPT-6.2 Sol, les brouillons GPT-6.3 Astra. Chaque appel est noté, sans contenu, dans le fichier journal ia-couts.jsonl du serveur (jasette-serveur -couts donne le total par jour)." to
        "The messages needed for the analysis go to OpenAI (ChatGPT API, no training), with your key and at your cost. Analyses and summaries use GPT-6.2 Sol, drafts GPT-6.3 Astra. Each call is recorded, without content, in the server's log file ia-couts.jsonl (jasette-serveur -couts gives the total per day).",
    "Les messages utiles à l'analyse partent chez Google (API Gemini), avec votre clé et à vos frais. Les analyses et les résumés utilisent Gemini 4 Hydrogen, les brouillons Gemini 4 Carbon. Prenez la clé d'un projet facturé : sur le palier gratuit, Google peut se servir des messages pour améliorer ses produits. Chaque appel est noté, sans contenu, dans le fichier journal ia-couts.jsonl du serveur (jasette-serveur -couts donne le total par jour)." to
        "The messages needed for the analysis go to Google (Gemini API), with your key and at your cost. Analyses and summaries use Gemini 4 Hydrogen, drafts Gemini 4 Carbon. Use a key from a billed project: on the free tier, Google may use the messages to improve its products. Each call is recorded, without content, in the server's log file ia-couts.jsonl (jasette-serveur -couts gives the total per day).",
    "Codex (ChatGPT en ligne de commande)" to "Codex (ChatGPT on the command line)",
    "Sur une machine qui joint le serveur, dans ~/.codex/config.toml :" to "On a machine that can reach the server, in ~/.codex/config.toml:",
    "chatgpt.com joint le serveur depuis Internet, comme claude.ai : la même adresse HTTPS publique. Plugins > + > Add custom MCP server, puis l'URL secrète ci-dessous, en remplaçant le nom public, sans authentification. Elle contient le jeton : gardez-la pour vous." to
        "chatgpt.com reaches the server from the Internet, like claude.ai: the same public HTTPS address. Plugins > + > Add custom MCP server, then the secret URL below, replacing the public name, with no authentication. It contains the token: keep it to yourself.",
    "Vérification…" to "Checking…",
    "Activer" to "Turn on",
    "À retenir (vous seul le voyez)" to "Worth remembering (only you see this)",
    "Rédaction en cours…" to "Writing…",
    "Brouillon prêt" to "Draft ready",
    "Glissez : → fait, ← plus tard" to "Swipe: → done, ← later",
    "Points de l'IA dans une conversation" to "AI points in a conversation",
    "Inverser" to "Swap",
    "Pour les points que l'IA retient dans une conversation (si l'IA est activée sur votre serveur). « Plus tard » les cache trois heures." to "For the points the AI keeps in a conversation (if AI is turned on on your server). « Not now » hides them for three hours.",
    // Deadlines (§10 bis): the date on a point, the ✨ on the avatar, Android Auto.
    "aujourd'hui" to "today",
    "demain" to "tomorrow",
    "hier" to "yesterday",
    "%1\$d %2\$s" to "%2\$s %1\$d",
    "%1\$s %2\$d" to "%1\$s, %2\$d",
    "janv." to "Jan",
    "févr." to "Feb",
    "mars" to "Mar",
    "avr." to "Apr",
    "mai" to "May",
    "juin" to "Jun",
    "juil." to "Jul",
    "août" to "Aug",
    "sept." to "Sep",
    "oct." to "Oct",
    "nov." to "Nov",
    "déc." to "Dec",
    "Échéance proche" to "Deadline soon",
    "Échéance passée" to "Deadline passed",
    "✨ Échéance" to "✨ Deadline",
    "✨ En retard" to "✨ Overdue",
    "Ajouter « %s » à mes contacts" to "Add “%s” to my contacts",
    "✓ Ajouté" to "✓ Added",
    "Fait" to "Done",
    "❓ À répondre :" to "❓ To answer:",
    "⏳ En attente :" to "⏳ Waiting:",
    "✅ Répondu :" to "✅ Answered:",
    "Rédaction…" to "Writing…",
    "Répondre avec le contexte" to "Reply with context",
    // « Résumé du sujet en cours », in groups (ui/Sujet.kt).
    "Résumé en cours…" to "Summarizing…",
    "Nouveau groupe" to "New group",
    "Créer le groupe" to "Create group",
    "Membres" to "Members",
    "Ajouter une photo" to "Add a picture",
    "Suivant" to "Next",
    "L’ambiance et l’emoji rapide sont visibles seulement pour toi dans Jasette. Tout le groupe voit le nom." to "The mood and quick emoji are yours alone, in Jasette. The name belongs to the group, for everyone.",
    "Visible seulement dans Jasette (le service ne permet pas de changer la photo du groupe)" to "Only visible in Jasette (the service doesn't let you change the group's picture)",
    "Membres du groupe" to "Group members",
    "Retirer la photo locale" to "Remove the local picture",
    "🔎 Provenance :" to "🔎 Source:",
    "Image enregistrée dans Photos" to "Image saved to Photos",
    "L'image n'a pas pu être enregistrée" to "The image couldn't be saved",
    "Tu t'es répondu" to "You replied to yourself",
    "Tu as répondu à" to "You replied to",
    "t'a répondu" to "replied to you",
    "a répondu à" to "replied to",
    "a répondu" to "replied",
    "Tu as répondu" to "You replied",
    "s'est répondu" to "replied to themself",
    "Réponse" to "Reply",
    "Photo du groupe envoyée" to "Group picture sent",
    "Photo gardée dans Jasette" to "Picture kept in Jasette",
    "La photo du groupe n'a pas pu être envoyée" to "The group picture couldn't be sent",
    "Sujet en cours (vous seul le voyez)" to "Current topic (only you see this)",
    "Nouveaux messages depuis ce résumé." to "New messages since this summary.",
    "Rien à résumer pour l'instant." to "Nothing to summarize yet.",
    "Le serveur Jasette ne répond pas. S'il est d'une version sans continuité de conversation, mettez-le à jour." to "The Jasette server isn't answering. If its version has no conversation continuity, update it.",
    "Branchez Claude (claude.ai, Claude Code), Grok (grok.com, Grok en ligne de commande), ChatGPT (chatgpt.com, Codex) ou Gemini (Gemini CLI) sur les messageries de ce serveur : ils pourront lister vos conversations, les lire et y chercher. Lire ne marque rien comme lu." to
        "Connect Claude (claude.ai, Claude Code), Grok (grok.com, the Grok command line), ChatGPT (chatgpt.com, Codex) or Gemini (Gemini CLI) to this server's messaging: they can list your conversations, read them and search them. Reading marks nothing as read.",
    "Fermée par défaut. Un jeton secret protège l'accès ; Fermer le révoque." to "Closed by default. A secret token protects access; Close revokes it.",
    "Ouvrir ma connexion MCP" to "Open my MCP connection",
    "Adresse du point MCP :" to "MCP endpoint address:",
    "Jeton (secret, comme un mot de passe) :" to "Token (secret, like a password):",
    "Le serveur n'a pas pu ouvrir le port MCP :" to "The server could not open the MCP port:",
    "Régénérer le jeton" to "Regenerate token",
    "Copié" to "Copied",
    "Se rappeler" to "Remember",
    "Je vais m'en rappeler !" to "I'll remember that!",
    "Sur une machine qui joint le serveur, dans un terminal :" to "On a machine that can reach the server, in a terminal:",
    "claude.ai joint le serveur depuis Internet : il lui faut une adresse HTTPS publique qui mène au port MCP. Au choix (à installer vous-même) : Tailscale Funnel (tailscale funnel PORT), Cloudflare Tunnel (cloudflared), ou un mandataire inverse (Caddy, nginx) avec un certificat." to
        "claude.ai reaches the server from the Internet: it needs a public HTTPS address leading to the MCP port. Your choice (to install yourself): Tailscale Funnel (tailscale funnel PORT), Cloudflare Tunnel (cloudflared), or a reverse proxy (Caddy, nginx) with a certificate.",
    "claude.ai n'envoie pas d'en-tête choisi : donnez-lui l'URL secrète ci-dessous (Réglages > Connecteurs > Ajouter un connecteur personnalisé), en remplaçant le nom public. Elle contient le jeton : gardez-la pour vous." to
        "claude.ai doesn't send custom headers: give it the secret URL below (Settings > Connectors > Add custom connector), replacing the public name. It contains the token: keep it to yourself.",
    "VOTRE-NOM-PUBLIC" to "YOUR-PUBLIC-NAME",
    "grok.com joint le serveur depuis Internet, comme claude.ai : la même adresse HTTPS publique. Connecteurs > Nouveau connecteur > Personnalisé, puis l'URL secrète ci-dessous, en remplaçant le nom public. Elle contient le jeton : gardez-la pour vous." to
        "grok.com reaches the server from the Internet, like claude.ai: the same public HTTPS address. Connectors > New connector > Custom, then the secret URL below, replacing the public name. It contains the token: keep it to yourself.",
    "Permettre d'envoyer des messages" to "Allow sending messages",
    "Désactivé par défaut. Seulement dans une conversation existante, au plus 5 envois par minute et 30 par heure." to
        "Off by default. Only in an existing conversation, at most 5 sends per minute and 30 per hour.",
    "Pas de connexion au serveur Jasette." to "No connection to the Jasette server.",
    "Le serveur Jasette ne répond pas. S'il est d'une version sans connexion MCP, mettez-le à jour." to
        "The Jasette server isn't answering. If its version has no MCP connection, update it.",
    // Settings → Appearance: themes and glass tints (as on desktop).
    "Verre" to "Glass",
    "EGA" to "EGA",
    "Expressif noir" to "Expressive Black",
    "Couleurs du système et formes arrondies." to "System colors and rounded shapes.",
    "Violet, sélection menthe et formes arrondies." to "Violet, mint highlights and rounded shapes.",
    "Aplats gris et fil noir, bulles plates." to "Flat grays, black thread, flat bubbles.",
    "Verre clair sur halos pastel." to "Light glass over pastel halos.",
    "Seize couleurs et police IBM, comme un PC de 1984." to "Sixteen colors and the IBM font, like a 1984 PC.",
    "Bleu ciel brillant, photos au cadre vert, style messagerie rétro." to "Glossy sky blue, photos in a green frame, retro messenger style.",
    "Gris rétro, reliefs biseautés, barre de titre verte, coins carrés." to "Retro gray, beveled edges, green title bar, square corners.",
    // Live's bubble-less thread (« Camille dit (19:24) : »).
    "%s dit (%s) :" to "%s says (%s):",
    "Moi (%s) :" to "Me (%s):",
    "Teinte du verre" to "Glass tint",
    "Choisissez le thème Verre pour changer de teinte." to "Pick the Glass theme to change the tint.",
    "Lavande" to "Lavender",
    "Rose" to "Pink",
    "Pêche" to "Peach",
    "Citron" to "Lemon",
    "Menthe" to "Mint",
    "Ciel" to "Sky",
    "Lilas" to "Lilac",
    "Corail" to "Coral",
    "Contact" to "Contact",
    " : " to ": ",
    "🎤 Message vocal" to "🎤 Voice message",
    "📎 Pièce jointe" to "📎 Attachment",
    "📷 Photo" to "📷 Photo",
    "Adresse du serveur" to "Server address",
    "adresse invalide" to "invalid address",
    "adresse vide" to "empty address",
    "affiche-t-il ce code de vérification ?" to "show this verification code?",
    "Appel dans" to "Call in",
    "Appeler" to "Call",
    "Appel vidéo" to "Video call",
    "Appel vidéo dans" to "Video call in",
    "Aucun compte connecté." to "No account connected.",
    "Aucune app de téléphone sur cet appareil" to "No phone app on this device",
    "Politique de confidentialité" to "Privacy policy",
    "Supprimer mes données" to "Delete my data",
    "Aucun navigateur pour ouvrir" to "No browser to open",
    "Aucun service n'est connecté sur ton serveur Jasette. Connecte-les sur le serveur." to "No service is connected on your Jasette server. Connect them on the server.",
    "Aujourd'hui" to "Today",
    "Automatique" to "Automatic",
    "Autonome" to "Standalone",
    "Pour utiliser le mode autonome, sans serveur, vous devez télécharger la version disponible sur jasette.net/downloads" to "To use standalone mode, without a server, you need to download the version available at jasette.net/downloads",
    "Aucun serveur jumelé" to "No server paired",
    "Pour changer de serveur, choisis « Ne plus l'utiliser », puis jumelle de nouveau." to "To change server, choose “Stop using it”, then pair again.",
    "Les mises à jour s'installent par la boutique d'applications." to "Updates are installed through the app store.",
    "Avec Facebook" to "With Facebook",
    "Avec Messenger" to "With Messenger",
    "Bienvenue dans Jasette" to "Welcome to Jasette",
    "Blanche" to "White",
    "Celle du téléphone" to "The phone's language",
    "ce n'est pas un serveur Jasette" to "this is not a Jasette server",
    "Cet appareil" to "This device",
    "Ce téléphone se connecte lui-même à tes services (Messenger, Instagram)." to "This phone connects to your services itself (Messenger, Instagram).",
    "Changer de mode" to "Change mode",
    "Chargement des conversations…" to "Loading conversations…",
    "Chiffré" to "Encrypted",
    "Client" to "Client",
    "Code à 6 chiffres" to "6-digit code",
    "Comment utiliser Jasette ici ?" to "How do you want to use Jasette here?",
    "Comptes" to "Accounts",
    "Connecté à tes messageries" to "Connected to your messaging services",
    "Connecté à ton serveur Jasette" to "Connected to your Jasette server",
    "Connecte un premier service :" to "Connect a first service:",
    "Connexion à Facebook" to "Sign in to Facebook",
    "Connexion à Google" to "Sign in to Google",
    "Connexion à Instagram" to "Sign in to Instagram",
    "Connexion à Messenger" to "Sign in to Messenger",
    "connexion fermée" to "connection closed",
    "connexion perdue" to "connection lost",
    "Continuer" to "Continue",
    "Déconnecter" to "Sign out",
    "Distribué" to "Delivered",
    "Échec" to "Failed",
    "Entre l'adresse du serveur et le code à 6 chiffres qu'il affiche." to "Enter the server's address and the 6-digit code it shows.",
    "Entre le NIP de 6 chiffres choisi dans Messenger pour restaurer tes anciennes conversations chiffrées." to "Enter the 6-digit PIN you chose in Messenger to restore your older encrypted chats.",
    "Envoi…" to "Sending…",
    "Envoi impossible pour l'instant" to "Can't send right now",
    "Envoyé" to "Sent",
    "Envoyer" to "Send",
    "Fermer" to "Close",
    "Garde la connexion à Google Messages, Messenger et Instagram (ou à ton serveur Jasette)." to "Keeps the connection to Google Messages, Messenger and Instagram (or to your Jasette server).",
    "Google Meet refuse l'appel vidéo direct" to "Google Meet refuses the direct video call",
    "Hier" to "Yesterday",
    "Historique chiffré de Messenger" to "Messenger encrypted history",
    "Icône de l'app" to "App icon",
    "Image indisponible" to "Image unavailable",
    "Indisponible" to "Unavailable",
    "Écouter le message vocal" to "Play the voice message",
    "Pause" to "Pause",
    "Micro indisponible" to "Microphone unavailable",
    "Autorise le micro pour envoyer un message vocal." to "Allow the microphone to send a voice message.",
    "Annuler le message vocal" to "Discard the voice message",
    "Enregistrement…" to "Recording…",
    "Message vocal trop court" to "Voice message too short",
    "Envoyer le message vocal" to "Send the voice message",
    "Message vocal" to "Voice message",
    "Poubelle" to "Trash",
    "Pour effacer les SMS et MMS du téléphone, supprime-les dans ton appli SMS par défaut. La poubelle de Jasette masque seulement la conversation." to "To delete SMS and MMS from this phone, delete them in your default SMS app. Jasette’s trash only hides the conversation.",
    "Ouvrir l’appli SMS" to "Open SMS app",
    "Masquer dans Jasette" to "Hide in Jasette",
    "Conversation masquée dans Jasette" to "Conversation hidden in Jasette",
    "Impossible d’ouvrir l’appli SMS par défaut. Ouvre-la manuellement." to "Unable to open your default SMS app. Open it manually.",
    "Supprimer sur %s…" to "Delete from %s…",
    "Conversation effacée" to "Conversation deleted",
    "Remettre" to "Put back",
    "Vider" to "Empty",
    "La poubelle est vide. « Effacer » est dans le menu d'une conversation, ou par un glissement (Réglages > Conversations)." to "The trash is empty. « Delete » is in a conversation's menu, or a swipe (Settings > Conversations).",
    "Rien n'est supprimé chez le service. Une conversation revient si la personne réécrit (pour bloquer pour de bon : Spam)." to "Nothing is deleted at the service. A conversation comes back if the person writes again (to block for good: Spam).",
    "Vider la poubelle ?" to "Empty the trash?",
    "Connecté, mais il manque encore : %s. Ouvre ta boîte de messages dans la page, ou réessaie." to "Signed in, but still missing: %s. Open your messages in the page, or try again.",
    "Ces conversations ne seront plus listées ici. Elles reviennent si la personne réécrit. Rien n'est supprimé chez le service." to "These conversations will no longer be listed here. They come back if the person writes again. Nothing is deleted at the service.",
    "le pont ne répond pas. Réessaie dans quelques secondes." to "the bridge does not answer. Try again in a few seconds.",
    "Indisponible · réessayer" to "Unavailable · retry",
    "Fichier introuvable" to "File not found",
    "Impossible d'ouvrir ce fichier" to "Can't open this file",
    "Aucune app pour ouvrir ce fichier" to "No app can open this file",
    "introuvable" to "not found",
    "Jasette en marche" to "Jasette running",
    "Jasette se connecte à chaque service." to "Jasette connects to each service itself.",
    "Jumelage annulé : les codes ne correspondaient pas." to "Pairing cancelled: the codes did not match.",
    "Langue" to "Language",
    "L'appel vidéo passe par l'app Google Meet, qui n'est pas installée." to "Video calls go through the Google Meet app, which is not installed.",
    "le certificat du serveur a changé : connexion refusée. S'il a été réinstallé, jumelle de nouveau." to "the server's certificate has changed: connection refused. If it was reinstalled, pair again.",
    "le code de jumelage a 6 chiffres" to "the pairing code has 6 digits",
    "Le lanceur peut prendre quelques secondes à montrer la nouvelle icône." to "The launcher may take a few seconds to show the new icon.",
    "Le pont ne démarre pas" to "The bridge does not start",
    "Le serveur" to "Does the server",
    "le serveur n'a pas confirmé le dépôt" to "the server did not confirm the upload",
    "le serveur n'a pas prouvé qu'il connaissait le code" to "the server did not prove it knew the code",
    "Les services se connectent et se déconnectent sur le serveur." to "Services are connected and disconnected on the server.",
    "Lu" to "Read",
    "Message" to "Message",
    "Messages plus anciens" to "Older messages",
    "Messenger : entre ton NIP pour restaurer l'historique chiffré" to "Messenger: enter your PIN to restore the encrypted history",
    "Ne plus l'utiliser" to "Stop using it",
    "NIP" to "PIN",
    "nom ou IP (port 47800 par défaut)" to "name or IP (port 47800 by default)",
    "Non" to "No",
    "Nouveaux messages" to "New messages",
    "Oui, jumeler" to "Yes, pair",
    "pas de certificat" to "no certificate",
    "Pas maintenant" to "Not now",
    "port invalide" to "invalid port",
    "Pour changer de serveur, choisis « Sur cet appareil », puis jumelle de nouveau." to "To change server, choose “On this device”, then pair again.",
    "Quitter" to "Quit",
    "Quitter Jasette (arrête les ponts)" to "Quit Jasette (stops the bridges)",
    "Quitter Jasette (se débranche du serveur)" to "Quit Jasette (disconnects from the server)",
    "Recommandé" to "Recommended",
    "Réglages" to "Settings",
    "réponse inattendue du serveur" to "unexpected answer from the server",
    "Restaurer" to "Restore",
    "Retour" to "Back",
    "Se brancher à ton serveur Jasette, qui garde les sessions. Sur Android, Google Messages ne peut se connecter que de cette façon." to "Connect to your Jasette server, which keeps the sessions. On Android, this is the only way Google Messages can connect.",
    "Se connecter" to "Sign in",
    "serveur injoignable" to "server unreachable",
    "Serveur Jasette" to "Jasette server",
    "Sombre" to "Dark",
    "Sur cet appareil" to "On this device",
    "Sur le serveur : jasette-serveur --jumeler (ou, au bureau, Réglages > Serveur Jasette > Jumeler un appareil). Entre ici son adresse et le code affiché." to "On the server: jasette-serveur --jumeler (or, on the desktop, Settings > Jasette server > Pair a device). Enter its address and the code shown here.",
    "Touche cet emoji dans Google Messages sur ton téléphone" to "Tap this emoji in Google Messages on your phone",
    "Tous les services passent par ton serveur : rien à connecter ici." to "All services go through your server: nothing to connect here.",
    "Se brancher à ton serveur Jasette, qui garde les sessions." to "Connect to your Jasette server, which keeps the sessions.",
    "Ce téléphone se connecte lui-même à tes services." to "This phone connects to your services itself.",
    "Garde la connexion à ton serveur Jasette." to "Keeps the connection to your Jasette server.",
    "Un autre serveur Jasette peut servir certains services. Favoris, archives et autres marques restent sur ton serveur principal." to
        "Another Jasette server can serve some services. Favorites, archives and other marks stay on your main server.",
    "Les notes de tes contacts, en petite bulle au-dessus des avatars du Head." to "Your contacts' notes, in a small bubble above the avatars of the Head.",
    "La photo d'un contact du téléphone remplace celle de la conversation, par le numéro." to "A phone contact's photo replaces the conversation's, matched by number.",
    "Aussi pour Messenger (par le nom)" to "Also for Messenger (by name)",
    "Aussi pour Instagram (par le nom)" to "Also for Instagram (by name)",
    "Aussi par le nom, sans numéro" to "Also by name, without a number",
    "Tous les services passent par ton serveur : rien à connecter ici. Google Messages fonctionne ainsi." to "All services go through your server: nothing to connect here. Google Messages works this way.",
    "Un instant…" to "One moment…",
    "Utiliser mon serveur Jasette" to "Use my Jasette server",
    "Votre serveur" to "Your server",
    "Tous vos services sont en ligne." to "All your services are online.",
    "Votre %s ne semble pas connecté." to "Your %s doesn't seem connected.",
    "%s se reconnecte…" to "%s is reconnecting…",
    "%s : pont arrêté." to "%s: bridge stopped.",
    "Serveur Jasette injoignable" to "Jasette server unreachable",
    "Vérification de vos services…" to "Checking your services…",
    "Détails" to "Details",
    "Vous : " to "You: ",
    "Démarrage" to "Starting",
    "Non connecté" to "Not connected",
    "Association" to "Pairing",
    "Connexion…" to "Connecting…",
    "Connecté" to "Connected",
    "Téléphone hors ligne" to "Phone offline",
    "Reconnexion…" to "Reconnecting…",
    "Pont arrêté" to "Bridge stopped",
    "Autoriser les SMS" to "Allow SMS",
    "Ouvrir les paramètres" to "Open settings",
    "Android bloque l'accès aux SMS pour les apps installées hors du Play Store. Dans la page de Jasette qui va s'ouvrir : touche ⋮ (en haut à droite) › « Autoriser les paramètres restreints », puis Autorisations › SMS › Autoriser. Reviens ensuite ici et touche de nouveau « Utiliser les SMS du téléphone »." to "Android blocks SMS access for apps installed outside the Play Store. On the Jasette page that opens: tap ⋮ (top right) › “Allow restricted settings”, then Permissions › SMS › Allow. Then come back and tap “Use phone SMS” again.",
    "appareil inconnu ou révoqué : jumelez-le de nouveau" to "unknown or revoked device: pair it again",
    "code de jumelage invalide ou expiré" to "invalid or expired pairing code",
    "trop d'essais, réessayez dans quelques minutes" to "too many attempts, try again in a few minutes",
    "trop d'essais" to "too many attempts",
    "impossible d'enregistrer l'appareil" to "could not register the device",
    // Rail, views, conversation menu, new message, search, appearance.
    "Affichage en deux volets sur grand écran" to "Two-pane layout on large screens",
    "Afficher l'heure de chaque message" to "Show the time of every message",
    "Pastille sur l'onglet Canaux" to "Badge on the Channels tab",
    "Le nombre d'espaces non lus, et le @ d'une mention, sur l'onglet Canaux." to "The number of unread spaces, and the @ of a mention, on the Channels tab.",
    "Pastille sur l'onglet Archives" to "Badge on the Archives tab",
    "Le nombre de conversations archivées non lues sur l'onglet Archives." to "The number of unread archived conversations on the Archives tab.",
    "Ajouter au Head" to "Add to Head",
    "Ajouter aux favoris" to "Add to favorites",
    "Annuler" to "Cancel",
    "Redemander la confirmation" to "Ask again",
    "Apparence" to "Appearance",
    "Archiver" to "Archive",
    "Archivée par le service : désarchive-la dans son app." to "Archived by the service: unarchive it in its app.",
    "Archives" to "Archive",
    "Aucun favori : ajoutez-en par un appui long sur une conversation." to "No favorites yet: long-press a conversation to add some.",
    "Aucun média dans les messages chargés." to "No media in the loaded messages.",
    "Message introuvable dans l’historique chargé." to "Message not found in the loaded history.",
    "Aucun résultat" to "No results",
    "Personnes" to "People",
    "Votre avatar" to "Your avatar",
    "Avatar de Google Messages" to "Google Messages avatar",
    "Votre fiche sur le téléphone" to "Your contact card on the phone",
    "Aucune photo trouvée" to "No photo found",
    "Avatar de Facebook" to "Facebook avatar",
    "Quand Messenger sera connecté" to "Once Messenger is connected",
    "Avatar d'Instagram" to "Instagram avatar",
    "Quand Instagram sera connecté" to "Once Instagram is connected",
    "Choisir une image…" to "Choose an image…",
    "Une image de votre téléphone" to "An image from your phone",
    "Initiale" to "Initial",
    "Sans photo" to "No photo",
    "Moi" to "Me",
    "Grosseur du texte des messages" to "Message text size",
    "Liste des conversations plus grosse" to "Larger conversation list",
    "Les services décochés sont cachés de la boîte de réception, des Head et des favoris. Rien n'est oublié : recochez-les pour les retrouver." to
        "Unchecked services are hidden from the inbox, the Head and favorites. Nothing is forgotten: check them again to bring them back.",
    "Noms, aperçus et Head plus gros" to "Bigger names, previews and Heads",
    "Texte des messages : %d %%" to "Message text: %d %%",
    "On se voit au chalet vendredi ?" to "See you at the cabin Friday?",
    "Oui ! J'apporte les guimauves." to "Yes! I'm bringing marshmallows.",
    "Message à %s sur %s" to "Message %s on %s",
    "ce contact" to "this contact",
    "Ne plus utiliser ce serveur ?" to "Stop using this server?",
    "Cet appareil se débranchera du serveur Jasette. Tes services restent connectés sur le serveur ; pour revenir, il faudra jumeler de nouveau avec un nouveau code." to "This device will disconnect from the Jasette server. Your services stay connected on the server; to come back, you will need to pair again with a new code.",
    "Aucun service connecté." to "No service connected.",
    "Aucune conversation" to "No conversations",
    "Aucune conversation archivée" to "No archived conversations",
    "Boîte de réception" to "Inbox",
    "Chaque bulle montre son heure, et sa date si ce n'est pas aujourd'hui." to "Each bubble shows its time, and its date if it isn't today.",
    "Chargement des archives…" to "Loading archive…",
    "Choisissez une conversation" to "Pick a conversation",
    "Descendre" to "Move down",
    "Désactivé" to "Off",
    "Désarchiver" to "Unarchive",
    "Désépingler" to "Unpin",
    "Effacer" to "Clear",
    "Elle sera supprimée de Google Messages, sur ton téléphone aussi. C'est définitif." to "It will be deleted from Google Messages, on your phone too. This cannot be undone.",
    "Favoris" to "Favorites",
    "Réception" to "Inbox",
    "La liste et la conversation côte à côte quand l'écran est large (téléphone déplié, tablette)." to "The list and the conversation side by side on a wide screen (unfolded phone, tablet).",
    "La liste, puis la conversation en plein écran, comme sur un téléphone plié." to "The list, then the conversation full screen, as on a folded phone.",
    "Monter" to "Move up",
    "Médias" to "Media",
    "Nom ou numéro de téléphone" to "Name or phone number",
    "＋ Ajouter un assistant" to "+ Add an assistant",
    "Ajouter un assistant" to "Add an assistant",
    "Impossible d’ouvrir le lien" to "Unable to open the link",
    "Ouvrir dans Grok" to "Open in Grok",
    "Ouvrir dans Muse" to "Open in Muse",
    "Application indisponible" to "App unavailable",
    "Fureteur de" to "Browser ·",
    "Se connecter à Google" to "Sign in to Google",
    "Connexion au site" to "Sign in to website",
    "Saisir les identifiants" to "Enter login",
    "Ouvre Dots dans l’application ChatGPT ou sur ordinateur." to "Open Dots in the ChatGPT app or on desktop.",
    "Ouvrir dans ChatGPT" to "Open in ChatGPT",
    "Ouvrir ChatGPT Dots" to "Open ChatGPT Dots",
    "Navigateur indisponible" to "Browser unavailable",
    "Application externe" to "External app",
    "Connecte ton Dot sur Jasette pour Linux" to "Connect your Dot in Jasette for Linux",
    "Nouveau message" to "New message",
    "Nouveau message par Google Messages" to "New message via Google Messages",
    "Trouver de nouveaux amis" to "Find new friends",
    "Chercher « %s » sur Snapchat" to "Search “%s” on Snapchat",
    "Écrivez un nom ou un pseudo (3 lettres ou plus)" to "Type a name or username (3 letters or more)",
    "Personne trouvée sur Snapchat." to "No one found on Snapchat.",
    "Snapchat n'a pas répondu. Réessayez dans un instant." to "Snapchat did not answer. Try again in a moment.",
    "Déjà ami" to "Already a friend",
    "Demande envoyée" to "Request sent",
    "Ajouter" to "Add",
    "Tout" to "All",
    "Créer un groupe" to "Create a group",
    "Créer" to "Create",
    "Un groupe reste sur un seul service" to "A group stays on a single service",
    "Pas encore offert pour ce service" to "Not offered yet for this service",
    "Nom du groupe (facultatif)" to "Group name (optional)",
    "Choisis au moins deux personnes" to "Pick at least two people",
    "Choisis les personnes du groupe" to "Pick the people for the group",
    "Nouvelle conversation Instagram" to "New Instagram chat",
    "Nouvelle conversation Messenger" to "New Messenger chat",
    "Nouveau message par WhatsApp" to "New WhatsApp message",
    "Nouvelle conversation WhatsApp" to "New WhatsApp chat",
    "Nouvelle conversation Signal" to "New Signal chat",
    "Nouvelle conversation Telegram" to "New Telegram chat",
    "Nouvelle conversation Bluesky" to "New Bluesky chat",
    "Nouvelle conversation Discord" to "New Discord chat",
    "Nouvelle conversation Reddit" to "New Reddit chat",
    // Reddit (Connexion.kt, Fil.kt).
    "Connexion à Reddit" to "Sign in to Reddit",
    // Threads (Connexion.kt, App.kt, Reglages.kt).
    "Connexion à Threads" to "Sign in to Threads",
    "Nouvelle conversation Threads" to "New Threads conversation",
    "Meta peut limiter ou bloquer le compte Threads, et le compte Instagram lié. À vos risques." to
        "Meta may limit or block the Threads account, and the linked Instagram account. At your own risk.",
    // TikTok, experimental (Connexion.kt, App.kt, Reglages.kt).
    "Connexion à TikTok" to "Sign in to TikTok",
    "TikTok : photos JPEG ou PNG seulement." to "TikTok: JPEG or PNG photos only.",
    "Nouvelle conversation TikTok" to "New TikTok conversation",
    "TikTok n'a pas d'API officielle pour les messages : Jasette passe par la messagerie de son site, ce que ses conditions n'autorisent pas. TikTok peut demander une vérification, fermer la session ou limiter le compte. À tes risques." to
        "TikTok has no official API for messages: Jasette goes through its website's messaging, which its terms don't allow. TikTok may ask for a verification, close the session or restrict the account. At your own risk.",
    // LinkedIn (Connexion.kt, App.kt).
    "Connexion à LinkedIn" to "Sign in to LinkedIn",
    "Nouvelle conversation LinkedIn" to "New LinkedIn conversation",
    // Snapchat, experimental (Snapchat.kt, ui/SnapchatUi.kt).
    "Nouvelle conversation Snapchat" to "New Snapchat conversation",
    "Expérimental" to "Experimental",
    "Nécessite un serveur Jasette" to "Requires a Jasette server",
    "Snapchat a bloqué l'accès : Jasette s'est arrêté." to "Snapchat blocked access: Jasette stopped.",
    "Snapchat demande de vous reconnecter." to "Snapchat asks you to log in again.",
    "Snapchat est indisponible." to "Snapchat is unavailable.",
    "Node.js manquant" to "Node.js missing",
    "module Snapchat introuvable" to "Snapchat helper missing",
    "téléchargement de Snapchat Web impossible" to "Snapchat Web download failed",
    "Snapchat Web a changé (mise à jour de Jasette requise)" to "Snapchat Web changed (Jasette update needed)",
    "Snapchat Web incomplet" to "Snapchat Web incomplete",
    "déjà ouvert ailleurs" to "already open elsewhere",
    "Snapchat : photos JPEG ou PNG seulement." to "Snapchat: JPEG or PNG photos only.",
    "Pour vous reconnecter : Jasette sur l'ordinateur, Comptes → Snapchat → Se reconnecter." to "To log in again: Jasette on the computer, Accounts → Snapchat → Log in again.",
    "Se connecte dans Jasette sur l'ordinateur (avertissement, puis web.snapchat.com) ; ce téléphone passe par le serveur." to "Logs in from Jasette on the computer (warning, then web.snapchat.com); this phone goes through the server.",
    "Reconnectez-vous dans Jasette sur l'ordinateur." to "Log in again from Jasette on the computer.",
    "Nouvelle conversation iMessage" to "New iMessage conversation",
    "Se connecte sur le serveur Jasette qui l'offre." to "Signs in on the Jasette server that offers it.",
    // Slack, GroupMe, IRC, Matrix, Mastodon, XMPP, Zulip (Ouverts.kt, Annuaire.kt, ui/Ouverts.kt, ui/Decouvrir.kt).
    "Erreur" to "Error",
    "Salons" to "Channels",
    "Clé refusée" to "Key refused",
    "Modifier le réseau" to "Edit network",
    "Ajouter un réseau" to "Add a network",
    "Reconnecter" to "Sign in again",
    "Ces personnes ne sont pas du même compte : choisis-les d'un seul compte." to "These people aren't on the same account: pick them from a single one.",
    "%d comptes" to "%d accounts",
    "Ajouter un compte %s" to "Add a %s account",
    "Ajouter un autre compte" to "Add another account",
    "Comptes %s" to "%s accounts",
    "Déconnecter ce compte ?" to "Disconnect this account?",
    "Connecter %s" to "Connect %s",
    "Coller le code à la place" to "Paste the code instead",
    "IRC n'a pas de compte : choisis un réseau et un pseudo. Le compte NickServ (SASL) est facultatif, mais certains salons l'exigent." to "IRC has no account: pick a network and a nickname. The NickServ (SASL) account is optional, but some channels require it.",
    "Autre" to "Other",
    "Nom du réseau" to "Network name",
    "Serveur (hôte)" to "Server (host)",
    "Port" to "Port",
    "Pseudo" to "Nickname",
    "Pseudo de rechange (facultatif)" to "Alternate nickname (optional)",
    "Compte NickServ / SASL (facultatif)" to "NickServ / SASL account (optional)",
    "Mot de passe SASL" to "SASL password",
    "Mot de passe du serveur (facultatif)" to "Server password (optional)",
    "Les mots de passe ne sont jamais affichés : retape-les s'il y en a." to "Passwords are never shown: type them again if there are any.",
    "Les mots de passe sont gardés par le pont IRC (IRC n'a pas de jeton)." to "Passwords are kept by the IRC bridge (IRC has no tokens).",
    "Ton serveur d'accueil (homeserver), ton identifiant Matrix et ton mot de passe. Jasette devient un appareil de plus de ton compte." to "Your homeserver, your Matrix ID and your password. Jasette becomes one more device of your account.",
    "Serveur d'accueil" to "Homeserver",
    "Utilisateur (@toi:matrix.org)" to "User (@you:matrix.org)",
    "Ton serveur passe par un fournisseur d'identité ?" to "Does your server use an identity provider?",
    "Se connecter avec SSO" to "Sign in with SSO",
    "Messages chiffrés : après la connexion, Jasette te demandera ta clé de récupération (Réglages > Comptes)." to "Encrypted messages: after signing in, Jasette will ask for your recovery key (Settings > Accounts).",
    "Ouvre cette adresse dans un navigateur, autorise Jasette, puis colle le code affiché." to "Open this address in a browser, authorize Jasette, then paste the code shown.",
    "Ouvrir dans le navigateur" to "Open in the browser",
    "Code d'autorisation" to "Authorization code",
    "Revenir à la page" to "Back to the page",
    "Ton instance Mastodon (ou compatible). Jasette n'affiche que tes messages privés." to "Your Mastodon (or compatible) instance. Jasette only shows your direct messages.",
    "Instance" to "Instance",
    "Ton instance te demandera d'autoriser Jasette ; Jasette ne voit jamais ton mot de passe." to "Your instance will ask you to authorize Jasette; Jasette never sees your password.",
    "Ton adresse XMPP (Jabber) et ton mot de passe." to "Your XMPP (Jabber) address and your password.",
    "Adresse (toi@exemple.org)" to "Address (you@example.org)",
    "Serveur:port (facultatif)" to "Server:port (optional)",
    "Avancé" to "Advanced",
    "XMPP n'a pas de jeton : le pont garde ton mot de passe, comme tout client XMPP. Les messages chiffrés OMEMO ne sont pas encore lisibles." to "XMPP has no tokens: the bridge keeps your password, like any XMPP client. OMEMO-encrypted messages can't be read yet.",
    "L'adresse de ton organisation Zulip, ton courriel, et ta clé API ou ton mot de passe." to "Your Zulip organization's address, your email, and your API key or password.",
    "Adresse du serveur (https://…)" to "Server address (https://…)",
    "Courriel" to "Email",
    "Avec une clé API" to "With an API key",
    "Clé API" to "API key",
    "Zulip : Paramètres personnels > Compte et confidentialité > Clé API." to "Zulip: Personal settings > Account & privacy > API key.",
    "Le mot de passe est échangé une fois contre une clé API ; il n'est jamais gardé." to "The password is exchanged once for an API key; it is never kept.",
    "Colle le jeton d'accès affiché sur dev.groupme.com (« Access Token », en haut à droite, après connexion). Ne le donne à personne : il ouvre ton compte." to "Paste the access token shown on dev.groupme.com (“Access Token”, top right, once signed in). Don't give it to anyone: it opens your account.",
    "Jeton GroupMe" to "GroupMe token",
    "Coller un jeton" to "Paste a token",
    "Réseaux IRC" to "IRC networks",
    "Modifier" to "Edit",
    "Retirer ce réseau ?" to "Remove this network?",
    "Jasette le quitte et oublie ses salons et ses conversations." to "Jasette leaves it and forgets its channels and conversations.",
    "Messages chiffrés de Matrix" to "Matrix encrypted messages",
    "Pour lire tes anciens messages chiffrés, entre la clé de récupération de ton compte (Element : Paramètres > Sécurité)." to "To read your earlier encrypted messages, enter your account's recovery key (Element: Settings > Security).",
    "Saisir la clé de récupération" to "Enter the recovery key",
    "Clé de récupération" to "Recovery key",
    "Valider" to "Confirm",
    "Découvrir" to "Discover",
    "Découvrir des salons" to "Discover channels",
    "Chercher un salon" to "Search for a channel",
    "Aucun salon trouvé" to "No channel found",
    "Liste partielle : le serveur n'a pas tout envoyé." to "Partial list: the server didn't send everything.",
    "Rejoindre par nom" to "Join by name",
    "Rejoindre un groupe" to "Join a group",
    "Rejoindre par nom ou lien" to "Join by name or link",
    "Lien d'invitation" to "Invite link",
    "@nom ou lien t.me/…" to "@name or t.me/… link",
    "Lien d'invitation (chat.whatsapp.com/…)" to "Invite link (chat.whatsapp.com/…)",
    "Tape un nom pour chercher des canaux et groupes publics." to "Type a name to search public channels and groups.",
    "WhatsApp n'a pas d'annuaire : colle le lien d'invitation d'un groupe ou d'une communauté." to "WhatsApp has no directory: paste the invite link of a group or community.",
    "%s demande d'attendre %d s." to "%s asks to wait %d s.",
    "Demande envoyée : un administrateur doit l'accepter." to "Request sent: an administrator has to accept it.",
    "Ce lien d'invitation est expiré ou invalide." to "This invite link has expired or is invalid.",
    "Rejoindre" to "Join",
    "Mot de passe du salon" to "Channel password",
    "%s demande un mot de passe." to "%s needs a password.",
    "nom du canal" to "channel name",
    "1 membre" to "1 member",
    "membres" to "members",
    "Rejoint" to "Joined",
    "Sur invitation" to "Invite only",
    "Ouvrir" to "Open",
    "Aucun salon rejoint : touche « Découvrir » pour en trouver." to "No channel joined: tap “Discover” to find some.",
    "Quitter le salon" to "Leave the channel",
    "Quitter le salon ?" to "Leave the channel?",
    "Tu te désabonnes de %s : tous ses sujets disparaissent de Jasette." to "You unsubscribe from %s: all its topics leave Jasette.",
    "Tu quittes %s. Tu pourras le rejoindre de nouveau avec « Découvrir »." to "You leave %s. You can join it again with “Discover”.",
    "Session Slack pas encore prête : réessaie dans un instant." to "Slack session not ready yet: try again in a moment.",
    "Connexion à Slack" to "Sign in to Slack",
    "Connexion à GroupMe" to "Sign in to GroupMe",
    "Terminer" to "Finish",
    "Terminer (%d espaces)" to "Finish (%d workspaces)",
    "Connecte-toi à Slack. Tu peux ouvrir plusieurs espaces de travail, puis touche « Terminer »." to "Sign in to Slack. You can open several workspaces, then tap “Finish”.",
    "Modifier le message" to "Edit message",
    "Retirer le message ?" to "Remove the message?",
    "Il sera retiré pour tout le monde." to "It will be removed for everyone.",
    "(modifié)" to "(edited)",
    "Nouvelle conversation Slack" to "New Slack conversation",
    "Nouvelle conversation GroupMe" to "New GroupMe conversation",
    "Nouvelle conversation IRC" to "New IRC conversation",
    "Nouvelle conversation Matrix" to "New Matrix conversation",
    "Nouvelle conversation Mastodon" to "New Mastodon conversation",
    "Nouvelle conversation XMPP" to "New XMPP conversation",
    "Nouvelle conversation Zulip" to "New Zulip conversation",
    "Salon introuvable." to "Channel not found.",
    "Ce salon est sur invitation seulement." to "This channel is invite-only.",
    "Tu es banni de ce salon." to "You are banned from this channel.",
    "Ce réseau exige un pseudo enregistré (NickServ)." to "This network requires a registered nickname (NickServ).",
    "Ce salon demande un mot de passe." to "This channel needs a password.",
    "Ce salon est plein." to "This channel is full.",
    "Trop de salons ou de demandes : réessaie plus tard." to "Too many channels or requests: try again later.",
    "Pas connecté à ce serveur." to "Not connected to this server.",
    "Refusé par le serveur." to "Refused by the server.",
    "Ce service n'a pas de salons publics." to "This service has no public channels.",
    // Other servers (ServeursAutres.kt, ui/Reglages.kt).
    "Autres serveurs" to "Other servers",
    "Un autre serveur Jasette peut servir certains services, par exemple iMessage depuis un Mac. Favoris, archives et autres marques restent sur ton serveur principal." to
        "Another Jasette server can serve some services, for example iMessage from a Mac. Favorites, archives and other marks stay on your main server.",
    "Un autre serveur Jasette peut servir certains services, par exemple iMessage depuis un Mac. Favoris, archives et autres marques restent sur cet appareil." to
        "Another Jasette server can serve some services, for example iMessage from a Mac. Favorites, archives and other marks stay on this device.",
    "Ajouter un serveur" to "Add a server",
    "Injoignable" to "Unreachable",
    "Ce serveur n'offre aucun service." to "This server offers no service.",
    "Utiliser ce serveur pour :" to "Use this server for:",
    "Retirer ce serveur" to "Remove this server",
    "Retirer ce serveur ?" to "Remove this server?",
    "Cet appareil oubliera ce serveur et ses accès. Ses services reviendront au serveur principal ; pour le réutiliser, il faudra jumeler de nouveau." to
        "This device will forget this server and its credentials. Its services will go back to the main server; to use it again, you'll have to pair again.",
    "Ce serveur est déjà jumelé." to "This server is already paired.",
    "Demande de message" to "Message request",
    "Accepter" to "Accept",
    "Ignorer" to "Ignore",
    // Discord (Discord.kt).
    "Connecter Discord" to "Connect Discord",
    "Scanne-le avec un autre appareil qui a Discord : Paramètres → Scanner le code QR." to
        "Scan it with another device that has Discord: Settings → Scan QR Code.",
    "Scanne le code QR avec Discord sur un autre appareil, puis confirme. Aucune adresse de serveur à saisir. Retrouve tes messages privés dans Conversations et les salons accessibles dans Groupes." to
        "Scan the QR code with Discord on another device, then confirm. No server address is needed. Find direct messages in Chats and available channels in Groups.",
    "Se connecter avec un code QR" to "Log in with a QR code",
    "Option avancée pour un jeton de session déjà disponible. Discord ne fournit pas de jeton personnel dans ses réglages. Ce secret donne accès au compte. Ne le partagez jamais. Les jetons de bot ne sont pas compatibles." to
        "Advanced option for an existing session token. Discord does not provide a personal token in Settings. This secret gives access to the account. Never share it. Bot tokens are not supported.",
    "Jeton Discord" to "Discord token",
    "Code lu. Confirme la connexion sur l'autre appareil, dans Discord." to "Code scanned. Confirm the login on the other device, in Discord.",
    "Discord n'autorise pas officiellement les clients tiers : utilise Jasette à tes risques. Jasette n'agit que sur tes actions." to
        "Discord doesn't officially allow third-party clients: use Jasette at your own risk. Jasette only acts on your actions.",
    // Bluesky (Bluesky.kt).
    "Connecter Bluesky" to "Connect Bluesky",
    "Jasette lit et envoie tes messages privés Bluesky. Il lui faut un mot de passe d'app qui a accès aux messages : dans Bluesky, Réglages → Confidentialité et sécurité → Mots de passe d'app → Ajouter, en cochant « Autoriser l'accès à vos messages privés ». Ton vrai mot de passe n'est jamais demandé." to
        "Jasette reads and sends your Bluesky direct messages. It needs an app password with access to messages: in Bluesky, Settings → Privacy and security → App passwords → Add, checking “Allow access to your direct messages”. Your real password is never asked for.",
    "Ouvrir les mots de passe d'app" to "Open app passwords",
    "Nom d'utilisateur ou courriel" to "Handle or email",
    "Mot de passe d'app" to "App password",
    // Telegram (Telegram.kt).
    "Connecter Telegram" to "Connect Telegram",
    "Application Telegram" to "Telegram app",
    "Telegram demande à chaque application son propre identifiant. Crée le tien, gratuitement : connecte-toi sur my.telegram.org avec ton numéro, ouvre « API development tools », remplis le formulaire (nom et nom court au choix), puis copie ici l'api_id et l'api_hash. Ils restent sur ce téléphone." to
        "Telegram requires each app to have its own identifier. Create yours for free: sign in at my.telegram.org with your number, open “API development tools”, fill in the form (any name and short name), then paste the api_id and api_hash here. They stay on this phone.",
    "Ouvrir my.telegram.org" to "Open my.telegram.org",
    "Application réglée. Pour la changer, entre un autre api_id et api_hash." to "App set. To change it, enter another api_id and api_hash.",
    "Enregistrer" to "Save",
    "Entre ton numéro Telegram, avec l'indicatif du pays : Telegram t'enverra un code." to
        "Enter your Telegram number, with the country code: Telegram will send you a code.",
    "Recevoir un code" to "Get a code",
    "Se connecter plutôt avec un code QR" to "Sign in with a QR code instead",
    "Se connecter plutôt avec mon numéro" to "Sign in with my number instead",
    "Entre le code que Telegram vient d'envoyer dans l'app Telegram (sur un autre appareil connecté), ou par SMS." to
        "Enter the code Telegram just sent in the Telegram app (on another signed-in device), or by SMS.",
    "Code" to "Code",
    "Ce compte est protégé par un mot de passe (vérification en deux étapes)." to
        "This account is protected by a password (two-step verification).",
    "Indice :" to "Hint:",
    "Mot de passe" to "Password",
    "Recommencer" to "Start over",
    "Scanne-le avec un autre appareil qui a Telegram : Paramètres → Appareils → Connecter un appareil." to
        "Scan it with another device that has Telegram: Settings → Devices → Link Desktop Device.",
    "Nouvelle conversation X" to "New X chat",
    "Connecte-le depuis Jasette sur ton ordinateur" to "Connect it from Jasette on your computer",
    "Supprimer : pas encore pour ce service." to "Delete: not yet for this service.",
    "Elle sera supprimée de Messenger, sur tous tes appareils. C'est définitif." to "It will be deleted from Messenger, on all your devices. This cannot be undone.",
    "Elle sera supprimée d'Instagram, sur tous tes appareils. C'est définitif." to "It will be deleted from Instagram, on all your devices. This cannot be undone.",
    "Plus" to "More",
    "Rechercher" to "Search",
    "Empiler les profils" to "Stack profiles",
    "Activée" to "On",
    "Désactivée" to "Off",
    "Ouverte" to "Open",
    "Fermée" to "Closed",
    "Tous les services passent par ton serveur." to "All services go through your server.",
    "Pour certains services seulement, par exemple iMessage depuis un Mac." to "For some services only, e.g. iMessage from a Mac.",
    "Rechercher dans la conversation" to "Search in conversation",
    "Recherche…" to "Searching…",
    "Retirer des favoris" to "Remove from favorites",
    "Retirer du Head" to "Remove from Head",
    "Réorganiser" to "Reorder",
    "Résultat précédent" to "Previous result",
    "Résultat suivant" to "Next result",
    "Sans nom" to "Unnamed",
    "Services" to "Services",
    // The Groups tab (PROTOCOLE.md §5.13).
    "Salons" to "Channels",
    "Aucun salon" to "No channels",
    "1 salon" to "1 channel",
    "salons" to "channels",
    "non lus" to "unread",
    "Aucun groupe" to "No groups",
    "Les serveurs, canaux et communautés de vos services apparaissent ici. Les groupes de personnes restent dans la boîte de réception." to "Servers, channels and communities from your services appear here. Group chats with people stay in the inbox.",
    "Chaînes" to "Channels",
    "Canaux" to "Channels",
    "Tous" to "All",
    "Vider le cache photo des canaux sur cet appareil ?" to "Clear cached channel photos on this device?",
    "Vider le cache" to "Clear cache",
    "Les messages sont conservés. Les photos seront téléchargées à nouveau au besoin." to "Messages are kept. Photos will download again when needed.",
    "Photos" to "Photos",
    "Supergroupes" to "Supergroups",
    "Canaux de diffusion" to "Broadcast channels",
    "Discussions de communauté" to "Community chats",
    "Autres" to "Others",
    "Replier" to "Collapse",
    "Déplier" to "Expand",
    "Serveur" to "Server",
    "Communauté" to "Community",
    "Tout marquer comme lu" to "Mark all as read",
    "Marquer comme lu" to "Mark as read",
    // Android Auto (Voiture.kt).
    "Dernier message" to "Latest message",
    "Récentes" to "Recent",
    "Nouveau" to "New",
    "Tout marquer comme lu ?" to "Mark all as read?",
    "Le salon non lu de %s sera marqué comme lu." to "The unread channel in %s will be marked as read.",
    "Les %d salons non lus de %s seront marqués comme lus." to "The %d unread channels in %s will be marked as read.",
    "Supprimer" to "Delete",
    "Supprimer la conversation" to "Delete conversation",
    "Supprimer la conversation ?" to "Delete conversation?",
    "Terminé" to "Done",
    "À :" to "To:",
    "Épingler en haut" to "Pin to top",
    "Épinglée" to "Pinned",
    // Attachments, reactions, check marks.
    "IA" to "AI",
    "Connectées" to "Connected",
    "Aucune session active" to "No active session",
    "Appareil photo" to "Camera",
    "Copier le texte" to "Copy text",
    "Copier le code" to "Copy code",
    "Copier le lien" to "Copy link",
    "Aperçus des liens" to "Link previews",
    "Jasette va chercher l'image et le titre des liens (par le serveur Jasette s'il y en a un). Les aperçus envoyés par le service restent affichés." to
        "Jasette fetches the image and title of links (through the Jasette server if there is one). Previews sent by the service are always shown.",
    "Fichier" to "File",
    "Joindre" to "Attach",
    "Mo au plus" to "MB max",
    "Vocaux" to "Voice messages",
    "Fichiers" to "Files",
    "Photos et vidéos" to "Photos and videos",
    "Plus de réactions" to "More reactions",
    "Quelqu'un" to "Someone",
    "Retirer" to "Remove",
    "Réactions" to "Reactions",
    "Vidéo" to "Video",
    "Vous" to "You",
    "est trop gros pour" to "is too large for",
    "lecture impossible" to "cannot be read",
    "Échec de l'envoi · Réessayer" to "Failed to send · Retry",
    // Settings → Gestures: swipes on the list's conversations.
    "Gestes" to "Gestures",
    "Conversations" to "Conversations",
    // Settings in sections (as on desktop).
    "Notifications" to "Notifications",
    "1 connecté" to "1 connected",
    "connectés" to "connected",
    "Dans la boîte de réception" to "In the inbox",
    "Notifications d'Android" to "Android notifications",
    "Sons, vibrations, bulles et notifications sur l'écran verrouillé se règlent dans Android." to "Sounds, vibration, bubbles and lock screen notifications are set in Android.",
    "Garder les conversations archivées hors de la boîte de réception" to "Keep archived conversations out of the inbox",
    "Afficher qui est en ligne et qui écrit" to "Show who's online and typing",
    "Point vert sur les contacts actifs et « … » quand on vous écrit." to "Green dot on active contacts and “…” when someone is typing.",
    "Écrit…" to "Typing…",
    "Écrit" to "Typing",
    "Sons" to "Sounds",
    "Bulle" to "Bubble",
    "Bois" to "Wood",
    "Aucun son" to "No sounds",
    "Muet" to "Muted",
    "Volume sur cet appareil. Chaque cran relâché fait entendre le son reçu." to "Volume on this device. Each notch you release plays the received sound.",
    "Dans la conversation ouverte : à l'envoi, à la réception et quand on vous écrit." to "In the open conversation: when you send, when you receive and when someone is typing.",
    "Un nouveau message ne les ramène plus dans la boîte de réception." to "A new message no longer brings them back to the inbox.",
    "Cacher les conversations plus anciennes de la boîte de réception" to "Hide older conversations from the inbox",
    "Selon leur dernier message. Les épinglées et les non lues restent ; Favoris, Archives et la recherche les montrent toujours." to "Based on their last message. Pinned and unread ones stay; Favorites, Archives and search always show them.",
    "Tout afficher" to "Show all",
    "jours" to "days",
    "Afficher" to "Show",
    "6 mois" to "6 months",
    "1 an" to "1 year",
    "1 conversation plus ancienne cachée" to "1 older conversation hidden",
    "conversations plus anciennes cachées" to "older conversations hidden",
    "Glisser vers la droite" to "Swipe right",
    "Glisser vers la gauche" to "Swipe left",
    "Répondre" to "Reply",
    // Message actions (long press, ui/Fil.kt) and « Transférer » (ui/Transfert.kt).
    "Transférer" to "Forward",
    "Répondre à %s" to "Replying to %s",
    "vous-même" to "yourself",
    "Pièce jointe" to "Attachment",
    "Annuler la réponse" to "Cancel reply",
    "Transféré à %s" to "Forwarded to %s",
    "Rien" to "Nothing",
    "Conversation archivée" to "Conversation archived",
    "Conversation désarchivée" to "Conversation unarchived",
    // Phone contacts: permission, Settings → Appearance.
    "Accès aux contacts" to "Contacts access",
    "Jasette peut montrer les photos de tes contacts et les proposer dans « Nouveau message ». Tes contacts restent sur ce téléphone : ils ne sont jamais envoyés au serveur ni aux services." to
        "Jasette can show your contacts' photos and suggest them in “New message”. Your contacts stay on this phone: they are never sent to the server or to the services.",
    "Plus tard" to "Not now",
    "Paramètres" to "Settings",
    "Accès aux contacts refusé" to "Contacts access denied",
    "Utiliser les photos de mes contacts" to "Use my contacts' photos",
    "La photo d'un contact du téléphone remplace celle de Google Messages, par le numéro." to
        "A phone contact's photo replaces the Google Messages one, matched by number.",
    "Aussi pour Messenger et Instagram (par le nom)" to "Also for Messenger and Instagram (by name)",
    "Seulement quand un seul contact porte exactement le nom de la conversation." to
        "Only when exactly one contact has the conversation's exact name.",
    // Settings → Appearance → Head grid.
    "Grille du Head" to "Head grid",
    "Le nombre d'avatars par rangée ; il y a autant de rangées qu'il faut pour tout le Head." to
        "Avatars per row; there are as many rows as the whole Head needs.",
    "%d de large" to "%d wide",
    // WhatsApp, Signal and X on this device (Association.kt, Connexion.kt).
    "Avec un numéro de téléphone" to "With a phone number",
    "Code QR" to "QR code",
    "Lier avec un code QR" to "Link with a QR code",
    "Lier Signal" to "Link Signal",
    "Associer WhatsApp" to "Link WhatsApp",
    "Associer plutôt avec un numéro de téléphone" to "Link with a phone number instead",
    "Afficher plutôt un code QR (pour un autre appareil)" to "Show a QR code instead (for another device)",
    "Scanne-le avec un autre téléphone qui a Signal (Paramètres → Appareils liés). Les anciens messages ne sont pas récupérés." to
        "Scan it with another phone that has Signal (Settings → Linked devices). Older messages are not retrieved.",
    "Scanne-le avec le téléphone qui a WhatsApp : Appareils connectés → Connecter un appareil." to
        "Scan it with the phone that has WhatsApp: Linked devices → Link a device.",
    "Le code se renouvelle tout seul." to "The code renews itself.",
    "Associer avec un numéro de téléphone" to "Link with phone number",
    "Entre le numéro du compte WhatsApp, avec l'indicatif du pays. WhatsApp te donnera un code à taper sur ce téléphone-là." to
        "Enter the WhatsApp account's number, with the country code. WhatsApp will give you a code to type on that phone.",
    "Numéro de téléphone" to "Phone number",
    "Obtenir le code" to "Get the code",
    "Réessayer" to "Try again",
    "Copier" to "Copy",
    "Dans WhatsApp : Appareils connectés → Connecter un appareil → Associer avec un numéro de téléphone" to
        "In WhatsApp: Linked devices → Link a device → Link with phone number instead",
    "Puis tape ce code. Le code expire après quelques minutes." to "Then type this code. It expires after a few minutes.",
    "Changer de numéro" to "Change number",
    "Connexion à X" to "Sign in to X",
    "Code d'accès X Chat" to "X Chat passcode",
    "X chiffre tes messages privés. Pour que Jasette puisse les lire, entre le code d'accès (4 chiffres) choisi dans X Chat. Jasette ne le garde pas." to
        "X encrypts your direct messages. For Jasette to read them, enter the 4-digit passcode you chose in X Chat. Jasette does not keep it.",
    "X verrouille X Chat après quelques codes faux." to "X locks X Chat after a few wrong codes.",
    "Code d'accès" to "Passcode",
    "Pas encore de code ? Active d'abord X Chat dans l'application X ou sur x.com/messages." to
        "No passcode yet? First turn on X Chat in the X app or at x.com/messages.",
    // Head, favorites and pins of an absent service (CacheMarques, ui/Absentes.kt).
    "chargement…" to "loading…",
    "déconnecté" to "disconnected",
    "se connecte…" to "is connecting…",
    "n'est pas connecté" to "is not connected",
    "Les messages de cette conversation s'afficheront dès que le service sera connecté." to
        "This conversation's messages will appear as soon as the service is connected.",
    "Réglages → Comptes" to "Settings → Accounts",
    // The Private list (Prive.kt, ui/Prive.kt).
    "Liste privée" to "Private list",
    "Privées" to "Private",
    "Rendre privée" to "Make private",
    "Retirer des privées" to "Remove from private",
    "Verrouiller" to "Lock",
    "Conversations privées" to "Private conversations",
    "Entre ton code" to "Enter your code",
    "Code incorrect" to "Wrong code",
    "Trop d'essais : attends" to "Too many tries: wait",
    "La Liste privée n'est pas activée." to "The private list is not turned on.",
    "Changer le code" to "Change the code",
    "Choisis un code à 6 chiffres" to "Choose a 6-digit code",
    "Entre le code une 2e fois" to "Enter the code again",
    "Les deux codes diffèrent : recommence." to "The codes don't match: try again.",
    "Entre le code actuel" to "Enter the current code",
    "Désactiver la liste" to "Turn off the list",
    "Il reste des conversations privées :" to "Private conversations left:",
    "Qu'en fait-on ?" to "What should happen to them?",
    "Les remettre dans l'app (conseillé)" to "Put them back in the app (recommended)",
    "Les garder cachées" to "Keep them hidden",
    "Cachées, elles ne se verront plus avant de réactiver la Liste privée." to
        "Hidden, they won't show again until the private list is turned back on.",
    "Confirmer : elles redeviennent normales" to "Confirm: they become normal again",
    "conversation(s) privée(s)" to "private conversation(s)",
    "Aucune conversation privée : ajoutez-en par le menu d'une conversation." to
        "No private conversations: add some from a conversation's menu.",
    "Des conversations cachées partout dans Jasette, qu'on rouvre par l'icône « Jasette privé » et un code à 6 chiffres. Le code reste sur cet appareil." to
        "Conversations hidden everywhere in Jasette, reopened through the “Jasette privé” icon and a 6-digit code. The code stays on this device.",
    "conversation(s) rendue(s) privée(s) sur un autre appareil reste(nt) cachée(s) ici. Active la Liste privée pour les voir." to
        "conversation(s) made private on another device stay hidden here. Turn on the private list to see them.",
    "« Rendre privée » apparaît dans le menu d'une conversation. Une conversation privée ne donne aucune notification. La vue se reverrouille en arrière-plan, ou après 1 minute sans toucher l'écran. La liste des privées est partagée par le serveur Jasette ; le code, jamais." to
        "“Make private” appears in a conversation's menu. A private conversation never notifies. The view locks again in the background, or after 1 minute without touching the screen. The private list is shared by the Jasette server; the code never is.",
    // Android's share menu (PartageActivity, ui/Partage.kt).
    "Partager dans Jasette" to "Share in Jasette",
    "Ajouter un message (facultatif)" to "Add a message (optional)",
    "Rechercher une conversation" to "Search a conversation",
    "Conversations récentes" to "Recent conversations",
    "Résultats" to "Results",
    "Aucune conversation pour l'instant. Ouvre Jasette pour connecter tes messageries." to
        "No conversations yet. Open Jasette to connect your messaging apps.",
    "Bluesky ne permet pas d'envoyer des fichiers en message privé. Choisis une autre conversation." to
        "Bluesky doesn't allow sending files in private messages. Choose another conversation.",
    "%s ne prend pas les fichiers" to "%s doesn't accept files",
    "Choisie" to "Selected",
    "Choisis une conversation" to "Choose a conversation",
    "Envoyer à %s" to "Send to %s",
    "Envoyer à %d conversations" to "Send to %d conversations",
    "Rien à partager : écris un message." to "Nothing to share: write a message.",
    "Envoi en cours…" to "Sending…",
    "Échec de l'envoi" to "Sending failed",
    "Préparation…" to "Preparing…",
    "Connexion à %s…" to "Connecting to %s…",
    "%s n'est pas connecté pour l'instant." to "%s isn't connected right now.",
    "Tu peux fermer : l'envoi continue en arrière-plan." to "You can close this: sending continues in the background.",
    // A conversation's Mood (ui/Mood.kt); the mood names are in MOODS.
    "Ambiance" to "Mood",
    "Appliquer" to "Apply",
    "Par défaut" to "Default",
    "Tu viens au chalet vendredi ?" to "Coming to the cabin on Friday?",
    "Oui ! J'apporte les guimauves 🔥" to "Yes! I'll bring the marshmallows 🔥",
    "Parfait, on t'attend !" to "Perfect, see you there!",
    // A conversation's quick emoji (ui/Mood.kt, ui/Fil.kt).
    "Réaction par défaut" to "Default reaction",
    "Touche deux fois un message pour ajouter ou retirer cette réaction." to "Double-tap a message to add or remove this reaction.",
    "Emoji rapide" to "Quick emoji",
    "Aucun" to "None",
    "Autre…" to "Other…",
    "Un bouton à droite de la zone d'écriture l'envoie d'un appui quand le champ est vide." to
        "A button right of the message box sends it in one tap when the box is empty.",
    // In-app update (MiseAJour.kt, ui/MiseAJourUi.kt).
    "À propos" to "About",
    "Créé par" to "Created by",
    "Version installée" to "Installed version",
    "Chercher une mise à jour" to "Check for updates",
    "Jasette est à jour." to "Jasette is up to date.",
    "Jasette %s est disponible" to "Jasette %s is available",
    "Mettre à jour" to "Update",
    "réseau mobile" to "mobile data",
    "Téléchargement…" to "Downloading…",
    "Widget Head : contour des indicateurs" to "Head widget: indicator rims",
    "Rappels importants" to "Important reminders",
    "Aucun rappel pour l'instant. Les échéances que l'IA trouve dans tes conversations s'affichent ici." to "No reminders for now. The deadlines the AI finds in your conversations show up here.",
    "Blanc" to "White",
    "Noir" to "Black",
    "Transparent" to "Transparent",
    "Le contour des points, ✨ et logos du widget sur l'écran d'accueil. Transparent : il découpe l'avatar et laisse voir le fond d'écran." to "The rim of the widget's dots, ✨ and logos on the home screen. Transparent: it cuts into the avatar and lets the wallpaper show.",
    "Ton Head est vide : appui long sur une conversation › Ajouter au Head." to "Your Head is empty: long-press a conversation › Add to Head.",
    "Téléchargement auto désactivé dans Messages" to "Auto-download is off in Messages",
    "Échec du téléchargement dans Messages · réessayer" to "Download failed in Messages · retry",
    "Pas encore reçue · toucher pour réessayer" to "Not received yet · tap to retry",
    "Vérification de l'empreinte SHA-256 et de la signature…" to "Checking the SHA-256 fingerprint and the signature…",
    "Android demande de confirmer l'installation." to "Android is asking you to confirm the installation.",
    "Pour installer la mise à jour, Android doit permettre à Jasette d'installer des apps. Active « Autoriser cette source » pour Jasette, puis reviens ici." to
        "To install the update, Android must allow Jasette to install apps. Turn on “Allow from this source” for Jasette, then come back here.",
    "Ouvrir les réglages" to "Open settings",
    "Version de développement (debug, installée par adb) : elle ne se met pas à jour elle-même." to
        "Development version (debug, installed with adb): it doesn't update itself.",
    "La version release %s est publiée sur jonathanguernon.net/jasette. Pour l'utiliser : désinstalle cette version de développement, puis installe l'APK du site. Les mises à jour suivantes se feront dans l'app." to
        "Release version %s is published on jonathanguernon.net/jasette. To use it: uninstall this development version, then install the APK from the site. Later updates will happen in the app.",
    "Impossible de joindre jonathanguernon.net. Réessaie plus tard." to "Can't reach jonathanguernon.net. Try again later.",
    "Le téléchargement a échoué. Vérifie ta connexion et réessaie." to "The download failed. Check your connection and try again.",
    "Le fichier téléchargé ne correspond pas à son empreinte SHA-256. Rien n'a été installé." to
        "The downloaded file doesn't match its SHA-256 fingerprint. Nothing was installed.",
    "Le fichier téléchargé n'est pas un APK valide. Rien n'a été installé." to "The downloaded file isn't a valid APK. Nothing was installed.",
    "Le fichier téléchargé n'est pas Jasette. Rien n'a été installé." to "The downloaded file isn't Jasette. Nothing was installed.",
    "Le fichier téléchargé n'est pas plus récent que la version installée." to "The downloaded file isn't newer than the installed version.",
    "Cette mise à jour n'est pas signée par le même certificat que la Jasette installée : Android la refuserait. Rien n'a été installé." to
        "This update isn't signed with the same certificate as the installed Jasette: Android would refuse it. Nothing was installed.",
    "L'installation n'a pas pu commencer." to "The installation couldn't start.",
    "Android refuse cette mise à jour : elle n'est pas signée par le même certificat que la Jasette installée." to
        "Android refuses this update: it isn't signed with the same certificate as the installed Jasette.",
    "L'installation a échoué." to "The installation failed.",
    // Phone SMS (PontSms, Settings → Google Messages, standalone mode).
    "Utiliser les SMS du téléphone" to "Use phone SMS",
    "Définir Jasette comme appli SMS par défaut" to "Set Jasette as default SMS app",
    "Jasette est ton appli SMS par défaut." to "Jasette is your default SMS app.",
    "Changer d’appli SMS" to "Change SMS app",
    "Ouvre les applications par défaut dans les paramètres Android." to "Open Default apps in Android settings.",
    "Le RCS ne fonctionnera pas dans ce mode" to "RCS will not work in this mode",
    "Si tu choisis Jasette par défaut, elle pourra lire, recevoir et supprimer tes SMS et MMS, et en envoyer à une personne à la fois. Des frais peuvent s’appliquer." to
        "As your default app, Jasette can read, receive and delete SMS and MMS, and send them to one person at a time. Carrier charges may apply.",
    "Pour garder le RCS dans Jasette, laisse Google Messages comme appli SMS par défaut et connecte-le à Jasette." to
        "To keep using RCS in Jasette, leave Google Messages as your default SMS app and connect it to Jasette.",
    "Pour utiliser le RCS, choisis Google Messages par défaut et connecte-le à Jasette." to
        "For RCS, set Google Messages as your default and connect it to Jasette.",
    "Photo trop volumineuse pour un MMS." to "Photo too large for MMS.",
    "MMS indisponibles sur cette carte SIM." to "MMS unavailable on this SIM.",
    "Choisis une photo ou une courte vidéo MP4 ou 3GP pour ce MMS." to "Choose a photo or a short MP4 or 3GP video for this MMS.",
    "Vidéo trop longue pour un MMS. Limite de la carte SIM : %d Ko." to "Video too long for MMS. SIM limit: %d KB.",
    "Envoi du MMS impossible. Vérifie la carte SIM et l’appli SMS par défaut." to "Unable to send MMS. Check the SIM and default SMS app.",
    "Échec de l’envoi du MMS. Vérifie les données mobiles." to "MMS failed. Check mobile data.",
    "Effacer du téléphone" to "Delete from phone",
    "Aucun message à effacer. Vérifie l’appli SMS par défaut." to "No messages to delete. Check your default SMS app.",
    "Messages à effacer définitivement de ce téléphone (%d). Les copies des destinataires resteront intactes. Les brouillons et les messages verrouillés ou en cours d’envoi sont conservés." to
        "Messages to permanently delete from this phone (%d). Recipients keep their copies. Drafts, locked messages and pending sends are kept.",
    "Suppression incomplète. Vérifie les messages restants." to "Deletion incomplete. Check the remaining messages.",
    "Chargement…" to "Loading…",
    "Envoyer un SMS" to "Send SMS",
    "Nouveau message sur ce téléphone" to "New message on this phone",
    "MMS non reçu. Touche pour réessayer." to "MMS download failed. Tap to retry.",
    "Nouveau MMS. Touche pour télécharger." to "New MMS. Tap to download.",
    "Télécharger les MMS en attente (%d)" to "Download pending MMS (%d)",
    "Échec du traitement du message. Vérifie les autorisations SMS." to "Message processing failed. Check SMS permissions.",
    "SMS du téléphone" to "Phone SMS",
    "Aucun fil correspondant sur ce téléphone." to "No matching conversation on this phone.",
    "Relais SMS connecté" to "SMS relay connected",
    "Relais SMS indisponible sur ce serveur" to "SMS relay unavailable on this server",
    "Un autre téléphone partage déjà ses SMS" to "Another phone is already sharing its SMS",
    "En attente de connexion au relais SMS" to "Waiting for the SMS relay to connect",
    "Désactiver le relais SMS" to "Disable SMS relay",
    "Activer le relais SMS" to "Enable SMS relay",
    "Les appareils jumelés à ce serveur pourront lire et envoyer des SMS et MMS avec ta carte SIM, y compris les codes de vérification, les photos et les vidéos. Des frais peuvent s’appliquer. Le téléphone doit rester connecté." to
        "Devices paired with this server will be able to read and send SMS and MMS using your SIM, including verification codes, photos and videos. Charges may apply. Your phone must stay connected.",
    "SMS et MMS de cet appareil, sans compte Google. Les messages RCS (chat) restent dans l'app Messages." to
        "SMS and MMS from this device, without a Google account. RCS (chat) messages stay in the Messages app.",
    "Jasette va lire les SMS et MMS de ce téléphone pour les afficher, et envoyer tes réponses par SMS. Android va demander l'accès aux SMS et aux contacts (pour les noms). Rien ne quitte le téléphone." to
        "Jasette will read this phone's SMS and MMS to show them, and send your replies by SMS. Android will ask for access to SMS and contacts (for names). Nothing leaves the phone.",
    "Sans l'accès aux SMS, Jasette ne peut pas lire ni envoyer tes messages texte. Tu peux l'accorder dans les paramètres d'Android (Jasette › Autorisations)." to
        "Without SMS access, Jasette can't read or send your text messages. You can grant it in Android settings (Jasette › Permissions).",
    "SMS : l'accès aux messages texte n'est pas accordé. Touche « Utiliser les SMS du téléphone » pour le redonner." to
        "SMS: access to text messages isn't granted. Tap “Use phone SMS” to grant it again.",
    "Le destinataire du SMS a changé." to "The SMS recipient has changed.",
    "Chaque ajout ou retrait envoie un SMS qui cite le message. Des frais peuvent s’appliquer." to "Adding or removing a reaction sends a text quoting the message. Charges may apply.",
    "Selon l’application, le destinataire verra la réaction ou le texto ci-dessous." to "Depending on their app, the recipient will see the reaction or the text below.",
    "Ne plus demander pour les réactions d’un seul SMS sur ce téléphone" to "Don’t ask again for single-part SMS reactions on this phone",
    "Impossible d’envoyer cette réaction. Vérifie la conversation et réessaie." to "Couldn’t send this reaction. Check the conversation and try again.",
    "Réaction par SMS" to "SMS reaction",
    "Réaction retirée" to "Reaction removed",
    "Redemander confirmation pour chaque réaction SMS sur ce téléphone" to "Ask for confirmation again for every SMS reaction on this phone",
    "Supprimer : seulement dans l'app SMS par défaut" to "Delete: only in the default SMS app",
    "SMS : conversation inconnue" to "SMS: unknown conversation",
    "SMS : l'envoi n'est pas permis. Touche « Utiliser les SMS du téléphone » dans les réglages." to
        "SMS: sending isn't allowed. Tap “Use phone SMS” in settings.",
    "Envoi aux groupes : pas encore en mode SMS" to "Sending to groups: not yet in SMS mode",
    "SMS non envoyé" to "SMS not sent",
    "Impossible d'ouvrir cette conversation SMS" to "Couldn't open this SMS conversation",
    // Automatic grouping (RegroupementAuto.kt, ui/GroupesAutoUi.kt).
    "Regrouper automatiquement" to "Group automatically",
    "Jasette range les expéditeurs automatiques dans une seule rangée, sur cet appareil, sans rien envoyer ailleurs. Les contacts, les favoris, les épinglées, les groupes et les conversations où vous avez écrit ne sont jamais regroupés." to
        "Jasette puts automated senders into a single row, on this device, without sending anything anywhere. Contacts, favorites, pinned conversations, groups and conversations you wrote in are never grouped.",
    "Codes de vérification" to "Verification codes",
    "livraisons, factures, alertes" to "deliveries, bills, alerts",
    "confirmations, rappels" to "confirmations, reminders",
    "virements, dépôts, achats, solde, paie" to "transfers, deposits, purchases, balance, pay",
    "Rendez-vous" to "Appointments",
    "Argent" to "Money",
    "Ce n'est pas un rendez-vous" to "Not an appointment",
    "Ce n'est pas de l'argent" to "Not about money",
    "Classer…" to "Classify…",
    "Reclasser…" to "Reclassify…",
    "Classer" to "Classify",
    "Reclasser" to "Reclassify",
    // Mute (Sourdine.kt, ui/SourdineUi.kt).
    "Mettre en sourdine…" to "Mute…",
    // Spam (Spam.kt, ui/SpamUi.kt).
    "Marquer comme spam" to "Mark as spam",
    "Marquer comme spam et envoyer STOP" to "Mark as spam and send STOP",
    "Envoie le message STOP à ce numéro pour te désinscrire." to "Sends the message STOP to this number to unsubscribe.",
    "Ce n'est pas du spam" to "Not spam",
    "Pas du spam" to "Not spam",
    "Tout vider" to "Empty all",
    "Spam" to "Spam",
    "Elle quitte la boîte de réception, ne notifie plus et va dans Réglages > Spam." to "It leaves the inbox, stops notifying and moves to Settings > Spam.",
    "Aucune conversation marquée comme spam. « Marquer comme spam » est dans le menu d'une conversation, sous « Classer… »." to "No conversation marked as spam. “Mark as spam” is in a conversation's menu, under “Classify…”.",
    "Mettre en sourdine" to "Mute",
    "Réactiver les notifications" to "Unmute",
    "En sourdine" to "Muted",
    "Pendant 1 heure" to "For 1 hour",
    "Pendant 8 heures" to "For 8 hours",
    "Pendant 24 heures" to "For 24 hours",
    "Pendant 1 semaine" to "For 1 week",
    "Jusqu'à ce que je la réactive" to "Until I turn it back on",
    "Les messages arrivent comme d'habitude, sans notification." to "Messages still arrive as usual, without notifications.",
    "Ne pas regrouper" to "Don't group",
    "Codes" to "Codes",
    "Promotions" to "Promotions",
    "Avis" to "Notices",
    "nouveau" to "new",
    "nouveaux" to "new",
    "Aucune conversation dans ce groupe" to "No conversations in this group",
    "Ce n'est pas un code" to "Not a code",
    "Ce n'est pas une promo" to "Not a promotion",
    "Ce n'est pas un avis" to "Not a notice",
)


// ---- The bridges' texts ----
//
// The (Go) bridges write their own texts in French: message removed,
// attachment, service message (« Alice a ajouté Bob »)… The server
// caches them as is: the client translates them when showing them
// (bubble, preview, notification, thread search), by recognizing the exact
// string, its start or its shape. Old bridges and old caches too.
// The same tables, word for word, as src/ponts_langue.rs (desktop): a desktop
// test checks it.

/** The codes of a message's `system` field (PROTOCOLE.md §5.14) and their text. */
internal val PONT_SYSTEME: List<Pair<String, String>> = listOf(
    "deleted" to "🚫 Message retiré",
    "call" to "📞 Appel",
    "history_cleared" to "Historique effacé",
    "safety_number_changed" to "🔐 Le numéro de sécurité de cette personne a changé",
    "decrypt_failed" to "⚠ Un message n'a pas pu être déchiffré : vérifie dans Signal sur le téléphone",
    // Matrix (key never came) and XMPP (OMEMO), pont-irc/INTEGRATION.md §4.
    "undecryptable" to "🔒 Message chiffré illisible (clé manquante)",
    "omemo_unsupported" to "🔒 message chiffré (OMEMO non pris en charge)",
)

/** A whole line. */
internal val PONT_EXACTS: List<Pair<String, String>> = listOf(
    "🚫 Message retiré" to "🚫 Message removed",
    "Message retiré" to "Message removed",
    "🚫 Message supprimé" to "🚫 Message deleted",
    "Message supprimé" to "Message deleted",
    "📷 Photo" to "📷 Photo",
    "🎬 Vidéo" to "🎬 Video",
    "🎤 Message vocal" to "🎤 Voice message",
    "📎 Pièce jointe" to "📎 Attachment",
    "📎 Fichier" to "📎 File",
    "📷 Photo (expirée)" to "📷 Photo (expired)",
    "📎 Fichier (expiré)" to "📎 File (expired)",
    "Autocollant" to "Sticker",
    "(autocollant)" to "(sticker)",
    "pièce jointe" to "attachment",
    "message vocal" to "voice message",
    "autocollant" to "sticker",
    "📍 Position" to "📍 Location",
    "📍 Position en direct" to "📍 Live location",
    "📞 Appel" to "📞 Call",
    "Historique effacé" to "History cleared",
    "Le groupe est devenu un supergroupe" to "The group became a supergroup",
    "🔒 Conversation chiffrée" to "🔒 Encrypted conversation",
    "🔒 Message chiffré pas encore lisible (il arrivera peut-être plus tard)" to "🔒 Encrypted message not readable yet (it may arrive later)",
    "🔒 Message chiffré dans un format que Jasette ne sait pas encore lire : ouvre X pour le voir." to "🔒 Encrypted message in a format Jasette can't read yet: open X to see it.",
    "🔒 Message chiffré illisible (clé du fil manquante)." to "🔒 Unreadable encrypted message (missing thread key).",
    "📍 Partage de position en direct (visible dans Messenger)" to "📍 Live location sharing (visible in Messenger)",
    "👤 Fiche de contact (visible dans Messenger)" to "👤 Contact card (visible in Messenger)",
    "(contenu partagé : ouvre Messenger)" to "(shared content: open Messenger)",
    "⤴ a remonté un message" to "⤴ bumped a message",
    "Aucun emoji" to "No emoji",
    "📞 Appel audio terminé" to "📞 Audio call ended",
    "📹 Appel vidéo terminé" to "📹 Video call ended",
    "📞 Appel audio manqué" to "📞 Missed audio call",
    "📹 Appel vidéo manqué" to "📹 Missed video call",
    "📞 Appel audio en cours" to "📞 Audio call in progress",
    "📹 Appel vidéo en cours" to "📹 Video call in progress",
    "(photo éphémère : ouvre Messenger)" to "(disappearing photo: open Messenger)",
    "📷 Photo éphémère : ouvre Instagram pour la voir" to "📷 Disappearing photo: open Instagram to see it",
    "🎬 Vidéo éphémère : ouvre Instagram pour la voir" to "🎬 Disappearing video: open Instagram to see it",
    "(pièce jointe non prise en charge)" to "(unsupported attachment)",
    "📞 Appel Signal : réponds sur le téléphone" to "📞 Signal call: answer on the phone",
    "📞 Appel de groupe Signal" to "📞 Signal group call",
    "🔐 Le numéro de sécurité de cette personne a changé" to "🔐 This person's safety number changed",
    "👁 Média à vue unique : ouvre Signal sur le téléphone pour le voir" to "👁 View-once media: open Signal on the phone to see it",
    "💸 Paiement Signal : ouvre Signal sur le téléphone" to "💸 Signal payment: open Signal on the phone",
    "🎁 Badge cadeau : ouvre Signal sur le téléphone" to "🎁 Gift badge: open Signal on the phone",
    "⏱ Messages éphémères désactivés" to "⏱ Disappearing messages off",
    "⚠ Un message n'a pas pu être déchiffré : vérifie dans Signal sur le téléphone" to "⚠ A message couldn't be decrypted: check Signal on the phone",
    "⏳ Message en attente (ouvre WhatsApp sur le téléphone s'il n'arrive pas)" to "⏳ Waiting for this message (open WhatsApp on the phone if it doesn't arrive)",
    "👁 Message à vue unique : ouvre WhatsApp sur le téléphone" to "👁 View-once message: open WhatsApp on the phone",
    "(vote dans Signal)" to "(vote in Signal)",
    "(vote sur le téléphone)" to "(vote on the phone)",
    "Demande de message" to "Message request",
    // Matrix, XMPP (pont-irc/INTEGRATION.md §4) and Slack (pont-slack/INTEGRATION.md §5).
    "🔒 Message chiffré illisible (clé manquante)" to "🔒 Encrypted message, unreadable (missing key)",
    "🔒 message chiffré (OMEMO non pris en charge)" to "🔒 encrypted message (OMEMO not supported)",
    "🔒 Message chiffré pas encore lisible" to "🔒 Encrypted message not readable yet",
    "Fil de discussion" to "Thread",
    // Names given by the bridges (conversation without a name, vanished account…).
    "Messages enregistrés" to "Saved Messages",
    "Note à moi-même" to "Note to Self",
    "Compte supprimé" to "Deleted Account",
    "Groupe" to "Group",
    "Conversation Messenger" to "Messenger conversation",
    "Conversation Instagram" to "Instagram conversation",
    "Conversation WhatsApp" to "WhatsApp conversation",
    "Conversation Signal" to "Signal conversation",
    "Conversation Telegram" to "Telegram conversation",
    "Conversation X" to "X conversation",
    "Conversation Threads" to "Threads conversation",
    "Conversation TikTok" to "TikTok conversation",
    "Conversation LinkedIn" to "LinkedIn conversation",
    "Conversation Snapchat" to "Snapchat conversation",
)

/** The start of a line (the rest is kept, translated if known). */
internal val PONT_DEBUTS: List<Pair<String, String>> = listOf(
    "↗️ Message transféré" to "↗️ Forwarded message",
    "↗ Transféré de " to "↗ Forwarded from ",
    "📊 Sondage : " to "📊 Poll: ",
    "⏱ Messages éphémères : " to "⏱ Disappearing messages: ",
    "👤 Contact : " to "👤 Contact: ",
    "👥 Contacts : " to "👥 Contacts: ",
    "Demande de message · " to "Message request · ",
    "↪ Vous : " to "↪ You: ",
)

/** The end of a line (a preview puts the whole message on one line). */
internal val PONT_FINS: List<Pair<String, String>> = listOf(
    "(vote dans Signal)" to "(vote in Signal)",
    "(vote sur le téléphone)" to "(vote on the phone)",
)

/** Shapes with names ({a}, {b}), with a fixed ending: recognized everywhere. */
internal val PONT_FORMES: List<Pair<String, String>> = listOf(
    "📞 {a} a lancé un appel" to "📞 {a} started a call",
    "{a} a quitté le groupe" to "{a} left the group",
    "{a} a rejoint le groupe" to "{a} joined the group",
    "{a} a changé l'image du groupe" to "{a} changed the group image",
    "{a} a changé la photo du groupe" to "{a} changed the group photo",
    "{a} a retiré la photo du groupe" to "{a} removed the group photo",
    "{a} a épinglé un message" to "{a} pinned a message",
    "{a} est maintenant sur Telegram" to "{a} is now on Telegram",
    "{a} a créé le groupe « {b} »" to "{a} created the group “{b}”",
    "{a} a renommé le groupe « {b} »" to "{a} renamed the group “{b}”",
    "Canal « {a} » créé" to "Channel “{a}” created",
    "👥 Invitation au groupe « {a} »" to "👥 Group invite “{a}”",
    "(message non pris en charge : ouvre {a})" to "(unsupported message: open {a})",
)

/** Shapes with a free ending: only for a service message (`kind` "admin"). */
internal val PONT_FORMES_SERVICE: List<Pair<String, String>> = listOf(
    "{a} a renommé le groupe : {b}" to "{a} renamed the group: {b}",
    "{a} a ajouté {b}" to "{a} added {b}",
    "{a} a retiré {b}" to "{a} removed {b}",
    // IRC (pont-irc/salons.go): a topic change, a kick (the reason follows in parentheses).
    "{a} a changé le sujet : {b}" to "{a} changed the topic: {b}",
    "{a} vous a expulsé de {b}" to "{a} kicked you from {b}",
)

private val PONT_EXACTS_MAP = PONT_EXACTS.toMap()

/** The (French) text of a `system` code, or null if unknown. */
fun texteSysteme(code: String): String? = PONT_SYSTEME.firstOrNull { it.first == code }?.second

/** A text from a bridge, in the UI language (see [traduirePontEn]). */
fun traduirePont(texte: String, service: Boolean = false): String =
    if (!Langue.anglais) texte else traduirePontEn(texte, service)

/**
 * Translates the bridges' known texts into English, line by line; the rest
 * is kept. [service]: a service message, where free-ending shapes
 * are also recognized.
 */
fun traduirePontEn(texte: String, service: Boolean = false): String {
    if (texte.isEmpty()) return texte
    val seule = '\n' !in texte
    return texte.split('\n').joinToString("\n") { ligneEn(it, service && seule) }
}

private fun ligneEn(l: String, service: Boolean): String {
    PONT_EXACTS_MAP[l]?.let { return it }
    for ((fr, en) in PONT_DEBUTS) {
        if (l.startsWith(fr)) {
            val reste = l.substring(fr.length)
            if (fr.endsWith(' ') || reste.isEmpty() || reste[0].isWhitespace()) return en + ligneEn(reste, false)
        }
    }
    // A reply's quote: « ↪ Alice : 📷 Photo ».
    if (l.startsWith("↪ ")) {
        val reste = l.substring(2)
        val i = reste.indexOf(" : ")
        if (i >= 0) {
            val cite = reste.substring(i + 3)
            val c = ligneEn(cite, false)
            if (c != cite) return "↪ " + reste.substring(0, i) + ": " + c
        }
        val c = ligneEn(reste, false)
        return if (c != reste) "↪ $c" else l
    }
    val formes = if (service) PONT_FORMES + PONT_FORMES_SERVICE else PONT_FORMES
    for ((fr, en) in formes) forme(l, fr, en)?.let { return it }
    for ((fr, en) in PONT_FINS) if (l.endsWith(fr)) return l.dropLast(fr.length) + en
    return l
}

/** Does [l] have the shape [fr] (« {a} a ajouté {b} »)? Its translation according to [en]. */
private fun forme(l: String, fr: String, en: String): String? {
    val fixes = ArrayList<String>()
    val trous = ArrayList<String>()
    var reste = fr
    while (true) {
        val i = reste.indexOf('{')
        if (i < 0) break
        fixes.add(reste.substring(0, i))
        trous.add(reste.substring(i, i + 3))
        reste = reste.substring(i + 3)
    }
    fixes.add(reste)
    if (!l.startsWith(fixes[0])) return null
    var s = l.substring(fixes[0].length)
    val valeurs = ArrayList<String>()
    for (k in 1 until fixes.size) {
        val fixe = fixes[k]
        val v: String
        if (k == fixes.size - 1) {
            if (!s.endsWith(fixe)) return null
            v = s.substring(0, s.length - fixe.length)
        } else {
            val i = s.indexOf(fixe)
            if (i < 0) return null
            v = s.substring(0, i)
            s = s.substring(i + fixe.length)
        }
        if (v.isBlank()) return null
        valeurs.add(v)
    }
    var t = en
    for ((trou, v) in trous.zip(valeurs)) t = t.replace(trou, noms(v))
    return t
}

/** « Quelqu'un » (someone), in a list of names (« Alice, quelqu'un »). */
private fun noms(v: String): String = v.split(", ").joinToString(", ") {
    when (it) {
        "Quelqu'un" -> "Someone"
        "quelqu'un" -> "someone"
        else -> it
    }
}

/** The friendly preview line (Resume.kt, src/resume.rs): the sentence, « {x} » is what was received or sent. */
internal val RESUME_VERBES: List<Pair<String, String>> = listOf(
    "Vous avez reçu {x}" to "You received {x}",
    "Vous avez envoyé {x}" to "You sent {x}",
    "Vous avez passé {x}" to "You made {x}",
)

/** What was received or sent (« {n} »: a count). Same table as src/resume.rs (a desktop test checks it). */
internal val RESUME_NOMS: List<Pair<String, String>> = listOf(
    "une photo" to "a photo",
    "{n} photos" to "{n} photos",
    "une vidéo" to "a video",
    "{n} vidéos" to "{n} videos",
    "un GIF" to "a GIF",
    "un autocollant" to "a sticker",
    "un message vocal" to "a voice message",
    "un fichier" to "a file",
    "{n} fichiers" to "{n} files",
    "une position" to "a location",
    "une position en direct" to "a live location",
    "un contact" to "a contact",
    "un sondage" to "a poll",
    "un appel" to "a call",
    "un appel de groupe" to "a group call",
    "un snap" to "a snap",
    "une photo ou une vidéo" to "a photo or video",
    "une photo éphémère" to "a disappearing photo",
    "une vidéo éphémère" to "a disappearing video",
    "un média à vue unique" to "a view-once media",
    "un message à vue unique" to "a view-once message",
    "un contenu partagé" to "shared content",
    "un paiement" to "a payment",
    "un badge cadeau" to "a gift badge",
    "un Reel Facebook" to "a Facebook Reel",
    "une vidéo Facebook" to "a Facebook video",
    "une publication Facebook" to "a Facebook post",
    "un Reel Instagram" to "an Instagram Reel",
    "une publication Instagram" to "an Instagram post",
    "une story Instagram" to "an Instagram story",
    "une vidéo YouTube" to "a YouTube video",
    "un Short YouTube" to "a YouTube Short",
    "un TikTok" to "a TikTok",
    "une publication X" to "an X post",
    "une publication Reddit" to "a Reddit post",
    "un lien Spotify" to "a Spotify link",
    "un lieu" to "a place",
    "un lien" to "a link",
)
