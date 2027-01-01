package ca.jasette.android

import android.graphics.Bitmap
import android.graphics.Canvas
import android.os.Looper
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import ca.jasette.android.ui.Apparence
import ca.jasette.android.ui.App
import ca.jasette.android.ui.JasetteTheme
import ca.jasette.android.ui.Theme
import org.junit.After
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.io.File
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId

/**
 * Phone screenshots of the real inbox in the dark and expressive themes,
 * filled with MADE-UP conversations (no server, no account, no network),
 * the same ones as the desktop screenshot (img/sombre.webp).
 *
 * Runs only when asked:
 *   JASETTE_CAPTURES=<output folder> JASETTE_AVATARS=<folder of camille.png, lea.png…>
 *   ./gradlew testDebugUnitTest --tests '*CapturesSiteTest*'
 * Avatars (optional, initials otherwise): camille, lea, maxime, olivier, sophie,
 * chalet, pixelnord, lecture, moi (.png), e.g. ../.cache/captures/avatars.
 * Robolectric's native graphics engine doesn't load under a path with spaces:
 * run Gradle through a link to the project without spaces (GRADLE_USER_HOME too).
 * The annotation below overrides the global LEGACY graphics mode of build.gradle.kts.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [30], qualifiers = "w400dp-h860dp-xxhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class CapturesSiteTest {
    private val sortie = System.getenv("JASETTE_CAPTURES")
    private val avatars = System.getenv("JASETTE_AVATARS")

    /**
     * Today at hh:mm (the desktop screenshot's clock times), never in the future:
     * before 16:46 (the latest one), the same clock times yesterday.
     */
    private val jour: LocalDate = LocalDate.now().let { if (LocalTime.now() < LocalTime.of(16, 47)) it.minusDays(1) else it }

    private fun aujourdhui(h: Int, m: Int) =
        jour.atTime(LocalTime.of(h, m)).atZone(ZoneId.systemDefault()).toInstant().toEpochMilli()

    private fun conv(id: String, nom: String, apercu: String, h: Int, m: Int, nonLu: Boolean = false,
                     groupe: Boolean = false, membres: List<String> = listOf(nom)) = Conv(
        id = id, name = nom, preview = apercu, fromMe = false, time = aujourdhui(h, m), unread = nonLu,
        group = groupe, rcs = Service.de(id) == Service.GOOGLE, color = "", members = membres, readOnly = false,
        archived = false, e2ee = false, number = "",
    )

    private fun remplir(dossierAvatars: File) {
        val camille = "100"; val sophie = "101"; val lecture = "102"; val lea = "m:2001"; val maxime = "i:3001"
        val chalet = "w:4001"; val olivier = "s:+15145550142"; val studio = "x:5001"
        Depot.convs.clear()
        Depot.convs.addAll(listOf(
            conv(camille, "Camille Tremblay", "Parfait, je réserve le chalet 🎉", 16, 46),
            conv(chalet, "Gang du chalet 🏔️", "Zoé : j'apporte la raclette", 16, 34, nonLu = true, groupe = true,
                membres = listOf("Zoé Gauthier", "William Leblanc", "Thomas Paquette")),
            conv(lea, "Léa Bouchard", "Tu viens au vernissage samedi ?", 16, 39, nonLu = true),
            conv(maxime, "Maxime Roy", "T'as vu ma dernière story ?", 16, 26, nonLu = true),
            conv(olivier, "Olivier Gagnon", "Le code est poussé, tu peux tester", 16, 13),
            conv(sophie, "Sophie Lavoie", "Merci pour hier soir !", 16, 0, nonLu = true),
            conv(studio, "Studio Pixel Nord", "On adore ton jeu ! Une entrevue ?", 15, 28, nonLu = true),
            conv(lecture, "Club de lecture 📚", "Justine : chapitre 12 pour jeudi", 13, 10, groupe = true,
                membres = listOf("Justine Ouellet", "Samuel Girard", "Emma Caron")),
        ))
        Depot.messages.clear()
        Depot.avatars.clear()
        for ((id, nom) in listOf(camille to "camille", sophie to "sophie", lecture to "lecture", lea to "lea",
            maxime to "maxime", chalet to "chalet", olivier to "olivier", studio to "pixelnord")) {
            val f = File(dossierAvatars, "$nom.png")
            if (f.isFile) Depot.avatars[id] = f.path
        }
        // As on desktop: Camille and the chalet gang pinned, eight in the Head.
        Marques.epingles.clear()
        Marques.epingles.addAll(listOf(camille, chalet))
        Marques.head.clear()
        Marques.head.addAll(listOf(camille, lea, chalet, maxime, olivier, studio, sophie, lecture))
    }

    /** A private `by mutableStateOf` property of [Depot], set anyway. */
    private fun <T> poser(champ: String, valeur: T) {
        etat<T>(champ).value = valeur
    }

    @Suppress("UNCHECKED_CAST")
    private fun <T> etat(champ: String, objet: Any = Depot): androidx.compose.runtime.MutableState<T> {
        val f = objet::class.java.getDeclaredField("$champ\$delegate").apply { isAccessible = true }
        return f.get(objet) as androidx.compose.runtime.MutableState<T>
    }

    /**
     * The singletons as they were before the screenshot: Robolectric can reuse its
     * sandbox (and these objects) for the next test classes, which must not start
     * with the made-up server and conversations.
     */
    private var restaurer: (() -> Unit)? = null

    private fun garderEtat() {
        val convs = Depot.convs.toList(); val messages = Depot.messages.toMap(); val avatarsConv = Depot.avatars.toMap()
        val etats = Depot.etats.toMap(); val serveur = Depot.serveur; val services = etat<Any?>("servicesBruts").value
        val epingles = Marques.epingles.toList(); val head = Marques.head.toList()
        val avatarSource = Marques.avatarSource; val avatarFichier = Marques.avatarFichier
        val theme = Apparence.theme; val langue = Langue.choix
        restaurer = {
            Depot.convs.clear(); Depot.convs.addAll(convs)
            Depot.messages.clear(); Depot.messages.putAll(messages)
            Depot.avatars.clear(); Depot.avatars.putAll(avatarsConv)
            Depot.etats.clear(); Depot.etats.putAll(etats)
            poser("serveur", serveur); poser("servicesBruts", services)
            Marques.epingles.clear(); Marques.epingles.addAll(epingles)
            Marques.head.clear(); Marques.head.addAll(head)
            etat<String>("avatarSource", Marques).value = avatarSource; etat<String?>("avatarFichier", Marques).value = avatarFichier
            Apparence.choisirTheme(theme); Langue.choisir(langue)
        }
    }

    @After fun remettre() {
        restaurer?.invoke()
        restaurer = null
    }

    private fun capture(nom: String, theme: Theme = Theme.SOMBRE) {
        val ctx = RuntimeEnvironment.getApplication()
        garderEtat()
        Langue.charger(ctx)
        Langue.choisir("fr")
        Apparence.charger(ctx)
        Apparence.choisirTheme(theme)
        Marques.charger(ctx)
        val copie = File(ctx.filesDir, "avatars-demo").apply { mkdirs() }
        File(avatars ?: "").listFiles()?.forEach { it.copyTo(File(copie, it.name), overwrite = true) }
        remplir(copie)
        File(copie, "moi.png").takeIf { it.isFile }?.let { Marques.choisirAvatar("fichier", it.path) }
        // A paired server (otherwise the welcome screen), serving the services shown.
        poser<ConfigServeur?>("serveur", ConfigServeur("demo:47800", "00", "jeton", "demo"))
        val services = listOf(Service.GOOGLE, Service.MESSENGER, Service.INSTAGRAM, Service.WHATSAPP, Service.SIGNAL, Service.X)
        poser("servicesBruts", services)
        Service.entries.forEach { Depot.etats[it] = if (it in services) Etat.PRET else Etat.NON_ASSOCIE }
        val activite = Robolectric.buildActivity(ComponentActivity::class.java).setup().get()
        activite.setContent { JasetteTheme { App(activite) } }
        repeat(20) {
            shadowOf(Looper.getMainLooper()).idleFor(java.time.Duration.ofMillis(100))
        }
        val vue = activite.window.decorView
        // Not laid out yet (another SDK or qualifiers): at the configured screen size.
        if (vue.width <= 0 || vue.height <= 0) {
            val m = ctx.resources.displayMetrics
            vue.measure(
                android.view.View.MeasureSpec.makeMeasureSpec(m.widthPixels, android.view.View.MeasureSpec.EXACTLY),
                android.view.View.MeasureSpec.makeMeasureSpec(m.heightPixels, android.view.View.MeasureSpec.EXACTLY),
            )
            vue.layout(0, 0, vue.measuredWidth, vue.measuredHeight)
        }
        require(vue.width > 0 && vue.height > 0) { "capture « $nom » : la fenêtre n'a pas de taille (${vue.width}×${vue.height})" }
        val bmp = Bitmap.createBitmap(vue.width, vue.height, Bitmap.Config.ARGB_8888)
        vue.draw(Canvas(bmp))
        File(sortie!!).mkdirs()
        File(sortie, "$nom.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    @Test fun listeSombre() { assumeTrue(sortie != null); capture("liste-sombre") }
    @Test fun listeExpressiveNoir() { assumeTrue(sortie != null); capture("liste-expressive-noir", Theme.EXPRESSIVE_DARK) }
    @Test fun listeExpressive() { assumeTrue(sortie != null); capture("liste-expressive", Theme.EXPRESSIVE) }
}
