package ca.jasette.android

import android.content.Context
import android.os.Build
import android.provider.Settings
import android.util.Base64
import android.util.Log
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedReader
import java.io.BufferedWriter
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.io.IOException
import java.io.InputStreamReader
import java.io.OutputStreamWriter
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Socket
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.RejectedExecutionException
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicLong
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocket
import javax.net.ssl.X509TrustManager

/*
 * The Jasette server client (`jasette-serveur`, see serveur/PROTOCOLE.md).
 * Translation of src/distant.rs (desktop):
 *
 * - a single TLS 1.3 connection per server, shared by the services;
 * - self-signed certificate pinned by its fingerprint (SHA-256 of the DER), no CA;
 * - automatic reconnection (1, 2, 4… 30 s; 60 s after a refusal);
 * - the server's file paths are downloaded (`get`) into a local
 *   cache and rewritten; `send_media` uploads the file first (`put`).
 *
 * The token is a secret: it never goes into the logs.
 */

private const val ETIQUETTE = "jasette-serveur"
private const val VERSION_PROTOCOLE = "jasette/1"
const val PORT_PAR_DEFAUT = 47800
/** The ports Tailscale Funnel can serve: where a server opened « sans Tailscale » may be, after 47800. */
val PORTS_FUNNEL = listOf(443, 8443, 10000)
private const val SILENCE_MAX_MS = 90_000
private const val ACCUEIL_MS = 20_000
private const val FRAICHEUR_MS = 600_000L
private const val MORCEAU_DEPOT = 256 shl 10
private val CLES_CHEMINS = setOf("path", "avatar", "photo", "image", "thumb", "fichier")

/** What we keep about a paired server (app private storage, MODE_PRIVATE). */
data class ConfigServeur(
    /** "host:port" (or "host", port 47800). */
    val adresse: String,
    /** SHA-256 of the server's certificate, lowercase hex (pinned). */
    val empreinte: String,
    /** This device's token: secret, like a password. */
    val jeton: String,
    /** The name under which the server knows this device. */
    val nomAppareil: String,
) {
    // Never the token in a log.
    override fun toString() = "ConfigServeur(adresse=$adresse, empreinte=$empreinte, jeton=…, nomAppareil=$nomAppareil)"

    companion object {
        private const val PREFS = "serveur"

        fun lire(ctx: Context): ConfigServeur? {
            val p = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
            if (p.getString("mode", "") != "client") return null
            val adresse = p.getString("adresse", "") ?: ""
            val empreinte = p.getString("empreinte", "") ?: ""
            val jeton = p.getString("jeton", "") ?: ""
            if (adresse.isEmpty() || empreinte.length != 64 || jeton.isEmpty()) return null
            return ConfigServeur(adresse, empreinte, jeton, p.getString("nom", "") ?: "")
        }

        /** null: « Sur cet appareil » (and the token is erased). */
        fun garder(ctx: Context, c: ConfigServeur?) {
            val e = ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().clear()
            if (c != null) {
                e.putString("mode", "client").putString("adresse", c.adresse).putString("empreinte", c.empreinte)
                    .putString("jeton", c.jeton).putString("nom", c.nomAppareil)
            }
            e.commit()
        }
    }
}

/** The result of [Jumelage.verifier], to have confirmed before pairing. */
data class Verification(val adresse: String, val code: String, val empreinte: String, val codeVerification: String) {
    override fun toString() = "Verification(adresse=$adresse, empreinte=$empreinte)"
}

/** A failed connection: [empreinte] or [refus] → wait 60 s before retrying. */
class ErreurLien(message: String, val empreinte: Boolean = false, val refus: Boolean = false) : IOException(message)

// ---------------------------------------------------------------------------
// Pairing (§3 of the protocol)
// ---------------------------------------------------------------------------

object Jumelage {
    /**
     * Step 1: connect without pinning, remember the fingerprint, read the welcome
     * and close. Nothing secret is sent. Blocking: off the main thread.
     */
    fun verifier(adresse: String, code: String): Verification {
        val c = normaliserCode(code)
        val a = ouvrir(adresse, null)
        a.lien.fermer()
        return Verification(adresse.trim(), c, a.empreinte, codeVerification(c, a.empreinte))
    }

    /** Step 2: pair, requiring the fingerprint seen in step 1. Blocking. */
    fun jumeler(v: Verification, nom: String): ConfigServeur {
        val a = ouvrir(v.adresse, v.empreinte)
        try {
            val nc = Base64.encodeToString(ByteArray(32).also { SecureRandom().nextBytes(it) }, Base64.NO_WRAP)
            val preuve = hmac(v.code, "$VERSION_PROTOCOLE/client|${a.empreinte}|${a.nonce}|$nc")
            a.lien.ecrire(
                JSONObject().put("jumeler", JSONObject().put("nom", nom.take(60)).put("nonce", nc).put("preuve", hex(preuve)))
                    .toString(),
            )
            val r = a.lien.lire()
            erreurDe(r)?.let { throw ErreurLien(t(it), refus = true) }
            val j = r.optJSONObject("jumele") ?: throw IOException(t("réponse inattendue du serveur"))
            val jeton = j.chaine("jeton")
            if (jeton.isEmpty()) throw IOException(t("réponse inattendue du serveur"))
            // The server in turn proves it knew the code.
            val attendue = hmac(v.code, "$VERSION_PROTOCOLE/serveur|${a.empreinte}|${a.nonce}|$nc")
            if (!MessageDigest.isEqual(attendue, deHex(j.chaine("preuve")))) {
                throw IOException(t("le serveur n'a pas prouvé qu'il connaissait le code"))
            }
            return ConfigServeur(v.adresse, a.empreinte, jeton, j.chaine("nom").ifEmpty { nom })
        } finally {
            a.lien.fermer()
        }
    }

    fun normaliserCode(code: String): String {
        val c = code.filter { it in '0'..'9' }
        if (c.length != 6) throw IOException(t("le code de jumelage a 6 chiffres"))
        return c
    }

    /** SHA-256("jasette/1/verification|code|empreinte") → 4 big-endian bytes mod 1,000,000. */
    fun codeVerification(code: String, empreinte: String): String {
        val s = MessageDigest.getInstance("SHA-256").digest("$VERSION_PROTOCOLE/verification|$code|$empreinte".toByteArray())
        val n = ((s[0].toLong() and 0xff) shl 24) or ((s[1].toLong() and 0xff) shl 16) or
            ((s[2].toLong() and 0xff) shl 8) or (s[3].toLong() and 0xff)
        return "%06d".format(n % 1_000_000)
    }

    /** This phone's name (the one from Android settings, otherwise the model). */
    fun nomAppareil(ctx: Context): String {
        val n = try {
            Settings.Global.getString(ctx.contentResolver, Settings.Global.DEVICE_NAME)
        } catch (_: Exception) {
            null
        }
        return (n?.takeIf { it.isNotBlank() } ?: "${Build.MANUFACTURER} ${Build.MODEL}").trim().take(60)
    }
}

private fun hmac(code: String, message: String): ByteArray {
    val m = Mac.getInstance("HmacSHA256")
    m.init(SecretKeySpec(code.toByteArray(Charsets.US_ASCII), "HmacSHA256"))
    return m.doFinal(message.toByteArray(Charsets.UTF_8))
}

private fun hex(b: ByteArray) = b.joinToString("") { "%02x".format(it.toInt() and 0xff) }

private fun deHex(s: String): ByteArray =
    ByteArray(s.length / 2) { i -> (s.substring(2 * i, 2 * i + 2).toIntOrNull(16) ?: 0).toByte() }

private fun erreurDe(v: JSONObject): String? {
    if (!v.has("erreur")) return null
    return v.chaine("texte").ifEmpty { v.chaine("erreur") }
}

// ---------------------------------------------------------------------------
// Pinned TLS
// ---------------------------------------------------------------------------

/** The port that answered last, per `….ts.net` name (this run only). */
private val dernierPort = java.util.concurrent.ConcurrentHashMap<String, Int>()

/**
 * The ports to try, in order. An address with a port, an IP or a name outside
 * Tailscale: its own port only. A `….ts.net` name without a port: 47800
 * (through Tailscale), then Funnel's ports (without Tailscale on this phone,
 * « moins sécuritaire »), so that the same address works both ways; the port
 * that answered last time goes first. Only a Jasette server is accepted there,
 * and once paired only the one with the pinned fingerprint.
 */
fun portsAEssayer(adresse: String): List<Int> {
    val (hote, port) = hotePort(adresse)
    val a = adresse.trim()
    val nom = nomSni(hote)
    if (':' in a || estIp(hote) || !nom.endsWith(".ts.net")) return listOf(port)
    val ports = (listOf(PORT_PAR_DEFAUT) + PORTS_FUNNEL).toMutableList()
    dernierPort[nom]?.let { if (ports.remove(it)) ports.add(0, it) }
    return ports
}

/** Is the host a literal IP address (v4 or v6), not a name? */
fun estIp(hote: String): Boolean {
    val h = hote.trim()
    if (':' in h) return true
    val p = h.split('.')
    return p.size == 4 && p.all { it.isNotEmpty() && it.length <= 3 && it.all(Char::isDigit) }
}

/**
 * The TLS server name (SNI) sent to [hote]. A DNS name is sent as is: a server
 * opened « sans Tailscale » is reached through Tailscale Funnel, which routes
 * by SNI. An IP has none to give: the fixed label. The certificate is pinned
 * by fingerprint either way, its name is never checked.
 */
fun nomSni(hote: String): String = if (estIp(hote)) "jasette-serveur" else hote.trim().trimEnd('.').lowercase()

/** Splits "host", "host:port", "[ipv6]:port" or a bare IPv6. */
fun hotePort(adresse: String): Pair<String, Int> {
    val a = adresse.trim()
    if (a.isEmpty()) throw IOException(t("adresse vide"))
    fun port(p: String) = p.toIntOrNull()?.takeIf { it in 1..65535 } ?: throw IOException("${t("port invalide")} : $p")
    if (a.startsWith("[")) {
        val f = a.indexOf(']')
        if (f < 0) throw IOException("${t("adresse invalide")} : $a")
        val reste = a.substring(f + 1)
        return a.substring(1, f) to if (reste.startsWith(":")) port(reste.drop(1)) else PORT_PAR_DEFAUT
    }
    return when (a.count { it == ':' }) {
        1 -> a.substringBefore(':') to port(a.substringAfter(':'))
        else -> a to PORT_PAR_DEFAUT
    }
}

/** A TLS connection: JSON lines both ways. */
private class Lien(private val sock: SSLSocket) {
    private val entree = BufferedReader(InputStreamReader(sock.inputStream, Charsets.UTF_8), 64 shl 10)
    private val sortie = BufferedWriter(OutputStreamWriter(sock.outputStream, Charsets.UTF_8), 64 shl 10)

    @Synchronized
    fun ecrire(ligne: String) {
        sortie.write(ligne)
        sortie.write("\n")
        sortie.flush()
    }

    /** A line, or null if the connection is closed. */
    fun ligne(): String? = entree.readLine()

    fun lire(): JSONObject = JSONObject(ligne() ?: throw IOException(t("connexion fermée")))

    fun delai(ms: Int) {
        sock.soTimeout = ms
    }

    fun fermer() {
        try {
            sock.close()
        } catch (_: Exception) {
        }
    }
}

private class Accueil(val lien: Lien, val empreinte: String, val nonce: String)

/**
 * TCP + TLS 1.3, with the [attendue] fingerprint required (or only remembered if
 * null), then reading the server's welcome. Blocking.
 */
private fun ouvrir(adresse: String, attendue: String?): Accueil {
    val hote = hotePort(adresse).first
    val ports = portsAEssayer(adresse)
    var premiere: ErreurLien? = null
    for (port in ports) {
        try {
            val a = ouvrirA(hote, port, attendue, court = ports.size > 1)
            if (ports.size > 1) dernierPort[nomSni(hote)] = port
            return a
        } catch (e: ErreurLien) {
            // The first error is the one shown: the usual port's. Another program on a
            // Funnel port (wrong certificate, no greeting) is not this server having changed.
            if (premiere == null) premiere = e
        }
    }
    throw premiere ?: ErreurLien(t("adresse vide"))
}

/** One port. [court]: one of several candidates, so shorter waits (a closed port must not hold the others back). */
private fun ouvrirA(hote: String, port: Int, attendue: String?, court: Boolean): Accueil {
    val ips = try {
        InetAddress.getAllByName(hote).toList()
    } catch (e: Exception) {
        throw ErreurLien("${t("serveur injoignable")} : $hote ${t("introuvable")}")
    }
    var brut: Socket? = null
    var derniere = ""
    for (ip in ips) {
        val s = Socket()
        try {
            s.connect(InetSocketAddress(ip, port), if (court) 4_000 else 10_000)
            brut = s
            break
        } catch (e: Exception) {
            derniere = e.message ?: e.toString()
            try {
                s.close()
            } catch (_: Exception) {
            }
        }
    }
    if (brut == null) throw ErreurLien("${t("serveur injoignable")} : $derniere")
    brut.tcpNoDelay = true
    // The greeting comes at once from a Jasette server; the usual wait comes back after it.
    brut.soTimeout = if (court) 6_000 else ACCUEIL_MS

    var vue: String? = null
    // No certificate authority: only the fingerprint counts.
    val epinglage = object : X509TrustManager {
        override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) =
            throw CertificateException("client")

        override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
            val feuille = chain?.firstOrNull() ?: throw CertificateException("pas de certificat")
            val e = hex(MessageDigest.getInstance("SHA-256").digest(feuille.encoded))
            vue = e
            if (attendue != null && e != attendue) throw CertificateException("empreinte du serveur inattendue")
        }

        override fun getAcceptedIssuers(): Array<X509Certificate> = arrayOf()
    }
    val sock: SSLSocket
    try {
        val ctx = SSLContext.getInstance("TLS")
        ctx.init(null, arrayOf(epinglage), SecureRandom())
        // The SNI name: the host itself when it is a name (Funnel routes by it).
        sock = ctx.socketFactory.createSocket(brut, nomSni(hote), port, true) as SSLSocket
        if ("TLSv1.3" in sock.supportedProtocols) sock.enabledProtocols = arrayOf("TLSv1.3")
        sock.startHandshake()
    } catch (e: Exception) {
        try {
            brut.close()
        } catch (_: Exception) {
        }
        val v = vue
        if (attendue != null && v != null && v != attendue) {
            throw ErreurLien(
                t("le certificat du serveur a changé : connexion refusée. S'il a été réinstallé, jumelle de nouveau."),
                empreinte = true,
            )
        }
        throw ErreurLien("${t("serveur injoignable")} : ${e.message ?: e}")
    }
    val empreinte = vue ?: run {
        sock.close()
        throw ErreurLien(t("pas de certificat"))
    }
    val lien = Lien(sock)
    val bonjour = try {
        lien.lire()
    } catch (e: Exception) {
        lien.fermer()
        throw ErreurLien("${t("serveur injoignable")} : ${e.message ?: e}")
    }
    if (bonjour.chaine("jasette") != "serveur") {
        lien.fermer()
        throw ErreurLien(t("ce n'est pas un serveur Jasette"))
    }
    if (court) brut.soTimeout = ACCUEIL_MS
    return Accueil(lien, empreinte, bonjour.chaine("nonce"))
}

// ---------------------------------------------------------------------------
// The shared connection (§4 to §6)
// ---------------------------------------------------------------------------

/**
 * The connection to a paired server, shared by the [PontDistant]s. It
 * connects and reconnects on its own in its own thread.
 *
 * [surMarques] receives, in order and on the events thread, each
 * `marques` frame (§5.5: the content of {"marques":{…}}), or null when the
 * connection drops. Null: the frames are ignored (an "other" server,
 * ServeursAutres.kt: the marks live on the main server only).
 *
 * [surLien] receives the link's state (on the connection thread): up, or
 * down with the error that keeps it down (null while (re)connecting).
 */
class ConnexionServeur(
    private val config: ConfigServeur,
    private val cache: File,
    /** Receives the `services` list of each `auth ok` (on the connection thread). */
    private val surServices: (List<String>) -> Unit = {},
    private val surLien: (Boolean, String?) -> Unit = { _, _ -> },
    private val surMarques: ((JSONObject?) -> Unit)? = null,
    /**
     * Receives the `contexte` frames of action `echeances` (on a separate
     * thread): the server's broadcast (id 0) and the reply to the request
     * sent after each connection (PROTOCOLE.md §10 bis). Null: never asked.
     */
    private val surEcheances: ((JSONObject) -> Unit)? = null,
    private val surTelephone: ((JSONObject) -> Unit)? = null,
) {
    @Volatile private var contactsGoogle: ((JSONObject) -> Unit)? = null

    // During local SMS mode no Google bridge is subscribed. Accept only its
    // directory events, before any message attachments are downloaded.
    fun suivreContactsGoogle(recu: ((JSONObject) -> Unit)?) {
        contactsGoogle = recu
        if (recu != null && lienCourant() != null) envoyerLigne(JSONObject().put("rejouer", "google").toString())
    }

    private val abonnes = ConcurrentHashMap<String, (JSONObject) -> Unit>()
    private val verrou = Any()
    /** The current connection (null during an outage) and the commands kept meanwhile. */
    private var lien: Lien? = null
    private val enAttente = ArrayList<String>()
    /** Expected replies (files, uploads), by request id. */
    private val attentes = ConcurrentHashMap<Long, LinkedBlockingQueue<JSONObject>>()
    /** Partial replies by id (contexte `repondre` with `flux`). */
    private val partiels = ConcurrentHashMap<Long, (String) -> Unit>()
    private val prochain = AtomicLong(1)
    @Volatile var ferme = false
        private set
    @Volatile private var dejaConnecte = false
    /** Since when (ms) the server has not been answering; 0 when the connection is up. */
    @Volatile var coupeDepuis: Long = System.currentTimeMillis()
        private set
    /** The services offered by the server (after auth). */
    @Volatile var services: List<String> = emptyList()
        private set
    private val vus = ConcurrentHashMap<String, Pair<File, Long>>()
    /** Personal contacts' photos: server path → local copy. */
    private val photos = ConcurrentHashMap<String, String>()

    /** The local copy of a server personal contact photo, if it is there. */
    fun photoLocale(distant: String): String? {
        photos[distant]?.let { if (File(it).isFile) return it }
        return File(cache, nomLocal(distant)).takeIf { it.isFile }?.path
    }

    /**
     * Uploads a personal contact photo (`"garder":"contact"`, PROTOCOLE.md
     * §6.2); returns its path on the server. Blocking: off the main thread.
     */
    fun televerserPhoto(local: File): String {
        val distant = televerser(local, garder = "contact")
        photos[distant] = local.path
        return distant
    }
    // Writes (commands from the main thread) go through a single thread.
    private val ecrivain: ExecutorService = Executors.newSingleThreadExecutor { Thread(it, "serveur-ecriture") }
    // Events: path rewriting (downloads) then delivery, in order.
    private val traitement: ExecutorService = Executors.newSingleThreadExecutor { Thread(it, "serveur-evenements") }
    // Attachments (`media`) separately: a message never waits behind images.
    private val traitementMedias: ExecutorService = Executors.newSingleThreadExecutor { Thread(it, "serveur-medias") }

    init {
        Thread(::boucle, "serveur-connexion").start()
    }

    private fun executer(ex: ExecutorService, r: () -> Unit) {
        try {
            ex.execute(r)
        } catch (_: RejectedExecutionException) {
        }
    }

    private fun lienCourant(): Lien? = synchronized(verrou) { lien }

    /** [surNouvelle] receives [svc]'s events (on a separate thread). */
    fun abonner(svc: String, surNouvelle: (JSONObject) -> Unit) {
        val l = lienCourant()
        abonnes[svc] = surNouvelle
        if (l == null) {
            val etat = if (dejaConnecte) "reconnecting" else "connecting"
            executer(traitement) { surNouvelle(JSONObject().put("ev", "state").put("state", etat)) }
        } else {
            // Already connected: the server replayed the state before we arrived.
            envoyerLigne(JSONObject().put("rejouer", svc).toString())
        }
    }

    /** The connection stays up without subscribers (marks, other servers' cards): [fermer] closes it. */
    fun desabonner(svc: String) {
        abonnes.remove(svc)
    }

    fun fermer() {
        ferme = true
        lienCourant()?.fermer()
        ecrivain.shutdown()
        traitement.shutdown()
        traitementMedias.shutdown()
    }

    private fun vers(svc: String, ev: JSONObject) {
        abonnes[svc]?.invoke(ev)
    }

    private fun versTous(ev: JSONObject) {
        executer(traitement) { for (cb in abonnes.values) cb(JSONObject(ev.toString())) }
    }

    /** Sends a line (from any thread), or keeps it for the next connection. */
    private fun envoyerLigne(ligne: String) {
        executer(ecrivain) {
            val l = synchronized(verrou) {
                lien ?: run {
                    if (enAttente.size >= 500) enAttente.removeAt(0)
                    enAttente.add(ligne)
                    null
                }
            } ?: return@executer
            try {
                l.ecrire(ligne)
            } catch (_: Exception) {
                l.fermer()
                synchronized(verrou) { enAttente.add(ligne) }
            }
        }
    }

    /**
     * Sends a `marques` frame right away, without keeping it during an
     * outage (the next replay will say where the server stands). False if down.
     */
    fun envoyerMarques(trame: JSONObject): Boolean {
        val l = lienCourant() ?: return false
        val ligne = trame.toString()
        executer(ecrivain) {
            try {
                l.ecrire(ligne)
            } catch (_: Exception) {
                l.fermer()
            }
        }
        return true
    }

    /** A command for the server's [svc] bridge. */
    fun envoyer(svc: String, commande: JSONObject) {
        when (commande.chaine("cmd")) {
            // Signalling belongs to the current connection only.
            "call" -> if (!envoyerMarques(JSONObject().put("svc", svc).put("cmd", commande))) {
                executer(traitement) {
                    vers(svc, JSONObject().put("ev", "call").put("action", "failed").put("reason", "network")
                        .put("call_id", commande.chaine("call_id")).put("conv", commande.chaine("conv")))
                }
            }
            // The bridge belongs to the server.
            "quit" -> {}
            "send_media" -> {
                if (commande.chaine("path").isEmpty()) {
                    envoyerLigne(JSONObject().put("svc", svc).put("cmd", commande).toString())
                    return
                }
                val cmd = JSONObject(commande.toString())
                Thread({
                    try {
                        cmd.put("path", televerser(File(cmd.chaine("path"))))
                        envoyerLigne(JSONObject().put("svc", svc).put("cmd", cmd).toString())
                    } catch (e: Exception) {
                        Log.w(ETIQUETTE, "téléversement : ${e.message}")
                        executer(traitement) {
                            vers(svc, JSONObject().put("ev", "error").put("where", "send").put("text", e.message ?: "?"))
                            vers(
                                svc,
                                JSONObject().put("ev", "sent").put("conv", cmd.opt("conv")).put("tmp_id", cmd.opt("tmp_id"))
                                    .put("ok", false),
                            )
                        }
                    }
                }, "serveur-televersement").start()
            }
            // The group's photo: uploaded first (§6.2), then its path on the server.
            "create_group", "set_group_photo" -> {
                if (commande.chaine("photo").isEmpty()) {
                    envoyerLigne(JSONObject().put("svc", svc).put("cmd", commande).toString())
                    return
                }
                val cmd = JSONObject(commande.toString())
                Thread({
                    try {
                        cmd.put("photo", televerser(File(cmd.chaine("photo"))))
                    } catch (e: Exception) {
                        // The group all the same, without its photo.
                        Log.w(ETIQUETTE, "téléversement de la photo du groupe : ${e.message}")
                        cmd.remove("photo")
                        executer(traitement) {
                            vers(svc, JSONObject().put("ev", "error").put("where", cmd.chaine("cmd")).put("text", t("La photo du groupe n'a pas pu être envoyée")))
                        }
                    }
                    // Changing the photo without one: nothing to send.
                    if (cmd.chaine("cmd") == "create_group" || cmd.chaine("photo").isNotEmpty()) {
                        envoyerLigne(JSONObject().put("svc", svc).put("cmd", cmd).toString())
                    }
                }, "serveur-televersement").start()
            }
            else -> envoyerLigne(JSONObject().put("svc", svc).put("cmd", commande).toString())
        }
    }

    private fun connecter(): Lien {
        val a = ouvrir(config.adresse, config.empreinte)
        try {
            a.lien.ecrire(JSONObject().put("auth", JSONObject().put("jeton", config.jeton)).toString())
            val r = a.lien.lire()
            erreurDe(r)?.let { throw ErreurLien(t(it), refus = true) }
            if (r.chaine("auth") != "ok") throw ErreurLien(t("réponse inattendue du serveur"))
            services = r.optJSONArray("services").chaines()
            a.lien.delai(SILENCE_MAX_MS)
            return a.lien
        } catch (e: ErreurLien) {
            a.lien.fermer()
            throw e
        } catch (e: Exception) {
            a.lien.fermer()
            throw ErreurLien("${t("serveur injoignable")} : ${e.message ?: e}")
        }
    }

    /** The connection thread: connect, read, reconnect. */
    private fun boucle() {
        var attente = 1000L
        var erreurDite = ""
        var etatDit = false
        while (!ferme) {
            val l = try {
                connecter()
            } catch (e: ErreurLien) {
                val texte = e.message ?: ""
                if (texte != erreurDite) {
                    Log.w(ETIQUETTE, "serveur ${config.adresse} : $texte")
                    surLien(false, texte)
                    if (e.empreinte || e.refus) {
                        versTous(JSONObject().put("ev", "error").put("where", "serveur").put("text", texte))
                    }
                    erreurDite = texte
                }
                if (!etatDit) {
                    versTous(JSONObject().put("ev", "state").put("state", if (dejaConnecte) "reconnecting" else "connecting"))
                    etatDit = true
                }
                if (e.empreinte || e.refus) attente = 60_000
                dormir(attente)
                if (attente < 30_000) attente = minOf(attente * 2, 30_000)
                continue
            }
            if (ferme) {
                l.fermer()
                break
            }
            Log.i(ETIQUETTE, "branché au serveur ${config.adresse}")
            attente = 1000
            erreurDite = ""
            dejaConnecte = true
            surLien(true, null)
            val gardees = synchronized(verrou) {
                lien = l
                coupeDepuis = 0
                ArrayList(enAttente).also { enAttente.clear() }
            }
            // After `lien`: a service added now asks for its state again ("rejouer").
            // A subscribed service the server doesn't offer is simply dropped by the depot (no error banner).
            surServices(services)
            gardees.forEach { envoyerLigne(it) }
            // The deadlines (§10 bis): asked once per connection, then broadcast on change.
            if (surEcheances != null) {
                val m = JSONObject().put("id", prochain.getAndIncrement()).put("action", "echeances")
                envoyerLigne(JSONObject().put("contexte", m).toString())
            }
            try {
                while (!ferme) {
                    val ligne = l.ligne() ?: break
                    if (ligne.isNotBlank()) trame(ligne, l)
                }
            } catch (_: Exception) {
            }
            synchronized(verrou) { lien = null }
            coupeDepuis = System.currentTimeMillis()
            l.fermer()
            // Pending file requests fail right away.
            val perdue = JSONObject().put("erreur", t("connexion perdue")).put("fin", true)
            attentes.values.forEach { it.offer(perdue) }
            attentes.clear()
            surMarques?.let { sm -> executer(traitement) { sm(null) } }
            if (ferme) break
            surLien(false, null)
            Log.w(ETIQUETTE, "serveur ${config.adresse} : connexion perdue")
            versTous(JSONObject().put("ev", "state").put("state", "reconnecting"))
            etatDit = true
            dormir(attente)
            attente = minOf(attente * 2, 30_000)
        }
    }

    private fun dormir(ms: Long) {
        val fin = System.currentTimeMillis() + ms
        while (!ferme && System.currentTimeMillis() < fin) Thread.sleep(200)
    }

    private fun trame(ligne: String, l: Lien) {
        val v = try {
            JSONObject(ligne)
        } catch (_: Exception) {
            Log.w(ETIQUETTE, "trame illisible du serveur")
            return
        }
        when {
            v.has("sms_phone") -> v.optJSONObject("sms_phone")?.let { surTelephone?.invoke(it) }
            v.has("svc") -> {
                val svc = v.chaine("svc")
                val ev = v.optJSONObject("ev") ?: return
                val contacts = contactsGoogle
                if (svc == "google" && contacts != null) {
                    when (ev.chaine("ev")) {
                        "conversations", "conversation", "avatar" -> executer(traitement) {
                            if (contactsGoogle === contacts) {
                                if (ev.chaine("ev") == "avatar") reecrire(ev)
                                contacts(ev)
                            }
                        }
                    }
                    return
                }
                if (estMedia(ev)) {
                    executer(traitementMedias) {
                        if (!abonnes.containsKey(svc)) return@executer
                        reecrireMedia(ev)
                        vers(svc, ev)
                    }
                    return
                }
                executer(traitement) {
                    if (!abonnes.containsKey(svc)) return@executer
                    reecrire(ev)
                    vers(svc, ev)
                }
            }
            v.has("marques") -> {
                val surM = surMarques ?: return
                val m = v.optJSONObject("marques") ?: return
                executer(traitement) {
                    // Personal contacts' photos: copied here before the marks
                    // go through (on replay too: a device arriving later receives them).
                    val perso = m.optJSONObject("contacts_perso")
                    if (perso != null) {
                        for (k in perso.keys()) {
                            val p = perso.optJSONObject(k)?.chaine("photo") ?: continue
                            if (p.startsWith("/") && photoLocale(p) == null) telecharger(p)?.let { photos[p] = it.path }
                        }
                    }
                    surM(m)
                }
            }
            v.has("ping") -> {
                val p = v.get("ping")
                executer(ecrivain) {
                    try {
                        l.ecrire(JSONObject().put("pong", p).toString())
                    } catch (_: Exception) {
                        l.fermer()
                    }
                }
            }
            v.has("fichier") || v.has("depose") || v.has("mcp") || v.has("apercu") || v.has("contexte") -> {
                val r = v.optJSONObject("fichier") ?: v.optJSONObject("depose") ?: v.optJSONObject("mcp")
                    ?: v.optJSONObject("apercu") ?: v.optJSONObject("contexte") ?: return
                // A draft as it is written (contexte `repondre` with `flux`): not the reply yet.
                if (r.has("partiel")) {
                    partiels[r.optLong("id", -1)]?.invoke(r.optString("partiel"))
                    return
                }
                // The deadlines, broadcast (id 0) or answered (§10 bis).
                if (v.has("contexte") && r.optString("action") == "echeances") {
                    surEcheances?.let { se -> executer(traitement) { se(r) } }
                }
                attentes[r.optLong("id", -1)]?.offer(r)
            }
        }
    }

    private fun estMedia(ev: JSONObject) = ev.optString("ev") == "media" && ev.optString("path").startsWith("/")

    /**
     * A `media`: the file copied here; if it could not be, the event
     * becomes a failure (no server path kept, no new request on its own).
     */
    private fun reecrireMedia(ev: JSONObject) {
        val local = telecharger(ev.optString("path"))
        if (local != null) {
            ev.put("path", local.path)
        } else {
            ev.remove("path")
            ev.put("error", "fichier du serveur non reçu")
        }
    }

    /** Replaces, at any depth, the server's paths with local copies. */
    private fun reecrire(x: Any?) {
        when (x) {
            is JSONObject -> for (k in x.keys().asSequence().toList()) {
                val valeur = x.opt(k)
                if (valeur is String && valeur.startsWith("/") && k in CLES_CHEMINS) {
                    telecharger(valeur)?.let { x.put(k, it.path) }
                } else {
                    reecrire(valeur)
                }
            }
            is JSONArray -> for (i in 0 until x.length()) reecrire(x.opt(i))
        }
    }

    private fun attendre(): Pair<Long, LinkedBlockingQueue<JSONObject>> {
        val id = prochain.getAndIncrement()
        val q = LinkedBlockingQueue<JSONObject>()
        attentes[id] = q
        return id to q
    }

    /**
     * The server's MCP connection (PROTOCOLE.md, §9): `etat`, `ouvrir`,
     * `fermer`, `regenerer` or `envoi` (with [envoi]). Blocking (10 s at
     * most): off the main thread.
     */
    fun commandeMcp(action: String, envoi: Boolean? = null): EtatMcp =
        EtatMcp.lire(requeteMcp(action, envoi))

    fun assistantsMcp(): List<String>? {
        val noms = requeteMcp("assistants", null).optJSONArray("assistants") ?: return null
        return List(noms.length()) { noms.optString(it) }
    }

    private fun requeteMcp(action: String, envoi: Boolean?): JSONObject {
        val l = lienCourant() ?: throw IOException(t("Pas de connexion au serveur Jasette."))
        val (id, q) = attendre()
        try {
            val m = JSONObject().put("id", id).put("action", action)
            if (envoi != null) m.put("envoi", envoi)
            val ligne = JSONObject().put("mcp", m).toString()
            executer(ecrivain) {
                try {
                    l.ecrire(ligne)
                } catch (_: Exception) {
                    l.fermer()
                }
            }
            val r = q.poll(10, java.util.concurrent.TimeUnit.SECONDS)
            if (r == null || (action != "assistants" && !r.has("port"))) {
                throw IOException(t("Le serveur Jasette ne répond pas. S'il est d'une version sans connexion MCP, mettez-le à jour."))
            }
            return r
        } finally {
            attentes.remove(id)
        }
    }

    /**
     * « Continuité de conversation » (serveur/contexte.go): a `contexte` frame
     * (`etat`, `cle`, `retirer`, `analyser`, `repondre`); its reply as is.
     * Blocking ([secondes] at most): off the main thread.
     */
    fun commandeContexte(m: JSONObject, secondes: Long, partiel: ((String) -> Unit)? = null): JSONObject {
        val l = lienCourant() ?: throw IOException(t("Pas de connexion au serveur Jasette."))
        val (id, q) = attendre()
        try {
            m.put("id", id)
            if (partiel != null) {
                m.put("flux", true)
                partiels[id] = partiel
            }
            val ligne = JSONObject().put("contexte", m).toString()
            executer(ecrivain) {
                try {
                    l.ecrire(ligne)
                } catch (_: Exception) {
                    l.fermer()
                }
            }
            return q.poll(secondes, java.util.concurrent.TimeUnit.SECONDS)
                ?: throw IOException(t("Le serveur Jasette ne répond pas. S'il est d'une version sans continuité de conversation, mettez-le à jour."))
        } finally {
            attentes.remove(id)
            partiels.remove(id)
        }
    }

    /**
     * A link's preview, requested from the server (PROTOCOLE.md, §5.9): the reply
     * (its `image` already copied here), or null if the server didn't make one.
     * Throws with no reply in 12 s (server older than previews).
     * Blocking: off the main thread.
     */
    fun apercu(url: String): JSONObject? {
        val l = lienCourant() ?: throw IOException("pas de connexion")
        val (id, q) = attendre()
        try {
            val ligne = JSONObject().put("apercu", JSONObject().put("id", id).put("url", url)).toString()
            executer(ecrivain) {
                try {
                    l.ecrire(ligne)
                } catch (_: Exception) {
                    l.fermer()
                }
            }
            val r = q.poll(12, TimeUnit.SECONDS) ?: throw IOException("pas de réponse")
            if (r.has("erreur")) return null
            val image = r.chaine("image")
            if (image.startsWith("/")) r.put("image", telecharger(image)?.path ?: "") else r.remove("image")
            return r
        } finally {
            attentes.remove(id)
        }
    }

    /**
     * The local copy of a server contact photo (an offered contact's icon,
     * ui/Continuite.kt), downloaded if needed. Blocking: off the main thread.
     */
    fun prendrePhoto(distant: String): String? {
        if (!distant.startsWith("/")) return null
        photoLocale(distant)?.let { return it }
        return telecharger(distant)?.path?.also { photos[distant] = it }
    }

    /** Local copy of a server file (nothing is resent if it hasn't changed). */
    internal fun recevoirMms(distant: String): File {
        require(distant.startsWith("/"))
        return checkNotNull(telecharger(distant))
    }

    internal fun deposerMms(local: File) = televerser(local)

    private fun telecharger(distant: String): File? {
        vus[distant]?.let { (f, quand) ->
            if (System.currentTimeMillis() - quand < FRAICHEUR_MS && f.isFile) return f
        }
        val nom = nomLocal(distant)
        val local = File(cache, nom)
        val l = lienCourant() ?: return null
        val (id, q) = attendre()
        var sortie: FileOutputStream? = null
        val partiel = File(cache, ".$nom.part")
        try {
            val connu = if (local.isFile) sha256Fichier(local) else ""
            l.ecrire(
                JSONObject().put("get", JSONObject().put("id", id).put("chemin", distant).put("sha256", connu)).toString(),
            )
            cache.mkdirs()
            while (true) {
                val m = q.poll(120, TimeUnit.SECONDS) ?: throw IOException("délai dépassé")
                m.chaine("erreur").let { if (it.isNotEmpty()) throw IOException(it) }
                if (m.optBoolean("inchange")) break
                if (sortie == null) sortie = FileOutputStream(partiel)
                val d = m.chaine("donnees")
                if (d.isNotEmpty()) sortie.write(Base64.decode(d, Base64.DEFAULT))
                if (m.optBoolean("fin")) {
                    sortie.close()
                    sortie = null
                    if (!partiel.renameTo(local)) throw IOException("renommage")
                    break
                }
            }
            vus[distant] = local to System.currentTimeMillis()
            return local
        } catch (e: Exception) {
            Log.w(ETIQUETTE, "fichier du serveur non reçu : ${e.message}")
            partiel.delete()
            return null
        } finally {
            try {
                sortie?.close()
            } catch (_: Exception) {
            }
            attentes.remove(id)
        }
    }

    /** Uploads a local file; returns its path on the server. Blocking. */
    private fun televerser(local: File, garder: String? = null): String {
        val taille = local.length()
        val l = lienCourant() ?: throw IOException(t("serveur injoignable"))
        val (id, q) = attendre()
        try {
            FileInputStream(local).use { f ->
                val morceau = ByteArray(MORCEAU_DEPOT)
                var envoye = 0L
                var premier = true
                while (true) {
                    var n = 0
                    while (n < morceau.size) {
                        val k = f.read(morceau, n, morceau.size - n)
                        if (k < 0) break
                        n += k
                    }
                    envoye += n
                    val fin = n < morceau.size || envoye >= taille
                    val put = JSONObject().put("id", id)
                        .put("donnees", Base64.encodeToString(morceau, 0, n, Base64.NO_WRAP)).put("fin", fin)
                    if (premier) {
                        put.put("nom", local.name)
                        if (garder != null) put.put("garder", garder)
                    }
                    premier = false
                    l.ecrire(JSONObject().put("put", put).toString())
                    // The server only answers at the end, or on error.
                    q.poll()?.chaine("erreur")?.let { if (it.isNotEmpty()) throw IOException(it) }
                    if (fin) break
                }
            }
            val m = q.poll(120, TimeUnit.SECONDS) ?: throw IOException(t("le serveur n'a pas confirmé le dépôt"))
            m.chaine("erreur").let { if (it.isNotEmpty()) throw IOException(it) }
            return m.chaine("chemin").ifEmpty { throw IOException("dépôt sans chemin") }
        } finally {
            attentes.remove(id)
        }
    }

    companion object {
        /** The local cache of a server's files: <files>/distant/<host>. */
        fun dossierCache(ctx: Context, adresse: String): File {
            val hote = adresse.trim().map { if (it.isLetterOrDigit() || it == '.' || it == '-') it else '_' }.joinToString("")
            return File(ctx.filesDir, "distant/$hote").apply { mkdirs() }
        }
    }
}

/** Local name of a server file: SHA-256 of the path (16 bytes) and its extension. */
private fun nomLocal(distant: String): String {
    val h = hex(MessageDigest.getInstance("SHA-256").digest(distant.toByteArray()).copyOf(16))
    val ext = distant.substringAfterLast('/').let { if ('.' in it) it.substringAfterLast('.') else "" }
        .filter { it.isLetterOrDigit() && it.code < 128 }.take(8)
    return if (ext.isEmpty()) h else "$h.$ext"
}

private fun sha256Fichier(f: File): String = try {
    val md = MessageDigest.getInstance("SHA-256")
    FileInputStream(f).use { e ->
        val buf = ByteArray(64 shl 10)
        while (true) {
            val n = e.read(buf)
            if (n < 0) break
            md.update(buf, 0, n)
        }
    }
    hex(md.digest())
} catch (_: Exception) {
    ""
}

// ---------------------------------------------------------------------------
// The server's MCP connection (for Claude)
// ---------------------------------------------------------------------------

/** The state of the server's MCP connection, as it answers the `mcp` frame. */
data class EtatMcp(
    val ouvert: Boolean,
    val jeton: String,
    val envoi: Boolean,
    val port: Int,
    val chemin: String,
    val adresses: List<String>,
    val ecoute: Boolean,
    val erreur: String?,
) {
    override fun toString() = "EtatMcp(ouvert=$ouvert, jeton=…, envoi=$envoi, port=$port)"

    /** The MCP endpoint URLs: first through [hote] (the one used to reach the server), then its addresses. */
    fun urls(hote: String): List<String> =
        (listOf(hote) + adresses).filter { it.isNotEmpty() }
            .map { h -> "http://${if (':' in h && !h.startsWith("[")) "[$h]" else h}:$port$chemin" }
            .distinct()

    companion object {
        fun lire(v: JSONObject): EtatMcp {
            val a = v.optJSONArray("adresses")
            return EtatMcp(
                ouvert = v.optBoolean("ouvert"),
                jeton = v.chaine("jeton"),
                envoi = v.optBoolean("envoi"),
                port = v.optInt("port", 47810),
                chemin = v.chaine("chemin").ifEmpty { "/mcp" },
                adresses = if (a == null) emptyList() else (0 until a.length()).map { a.optString(it) }.filter { it.isNotEmpty() },
                ecoute = v.optBoolean("ecoute"),
                erreur = v.chaine("erreur").ifEmpty { null },
            )
        }
    }
}

// ---------------------------------------------------------------------------
// A service's remote bridge
// ---------------------------------------------------------------------------

/** A service served by the Jasette server: same use as a [PontLocal]. */
class PontDistant(
    override val nom: String,
    private val cx: ConnexionServeur,
    surNouvelle: (JSONObject) -> Unit,
) : Pont {
    @Volatile private var arrete = false

    init {
        cx.abonner(nom, surNouvelle)
    }

    override fun envoyer(commande: JSONObject) {
        if (!arrete) cx.envoyer(nom, commande)
    }

    override fun vivant() = !arrete && !cx.ferme

    /** The bridge belongs to the server: we only disconnect. */
    override fun arreter() {
        if (arrete) return
        arrete = true
        cx.desabonner(nom)
    }
}
