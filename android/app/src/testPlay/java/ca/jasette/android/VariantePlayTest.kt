package ca.jasette.android

import android.graphics.Bitmap
import android.graphics.Canvas
import android.os.Looper
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import ca.jasette.android.ui.App
import ca.jasette.android.ui.Apparence
import ca.jasette.android.ui.JasetteTheme
import ca.jasette.android.ui.Theme
import org.junit.After
import org.junit.Assert.assertFalse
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

/**
 * The « play » variant (Google Play): no standalone mode, no update by APK.
 *
 * The welcome screen screenshots (choice, then « Autonome » tapped), FR and EN,
 * only when asked (same constraints as CapturesSiteTest: a path without spaces):
 *   JASETTE_CAPTURES=<output folder> ./gradlew testPlayDebugUnitTest --tests '*VariantePlayTest*'
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [30], qualifiers = "w400dp-h860dp-xxhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class VariantePlayTest {
    private val sortie = System.getenv("JASETTE_CAPTURES")

    @Test fun pasDeModeAutonome() {
        assertFalse(BuildConfig.PONTS)
        assertFalse(Depot.autonomePossible)
    }

    @Test fun pasDeMiseAJourParApk() {
        assertFalse(BuildConfig.MISE_A_JOUR_SITE)
        assertFalse(MiseAJour.actif)
        assertFalse(MiseAJour.carteVisible)
    }

    @Test fun pasDeSms() {
        assertFalse(Depot.smsActif)
    }

    @Suppress("UNCHECKED_CAST")
    private fun <T> etat(champ: String): androidx.compose.runtime.MutableState<T> {
        val f = Depot::class.java.getDeclaredField("$champ\$delegate").apply { isAccessible = true }
        return f.get(Depot) as androidx.compose.runtime.MutableState<T>
    }

    private var restaurer: (() -> Unit)? = null

    @After fun remettre() {
        restaurer?.invoke()
        restaurer = null
    }

    private fun capture(nom: String, langue: String, autonome: Boolean) {
        val ctx = RuntimeEnvironment.getApplication()
        val services = etat<Any?>("servicesBruts").value
        val theme = Apparence.theme
        val choix = Langue.choix
        restaurer = {
            etat<Any?>("servicesBruts").value = services
            Depot.accueilAutonome = false
            Apparence.choisirTheme(theme)
            Langue.choisir(choix)
        }
        Langue.charger(ctx)
        Langue.choisir(langue)
        Apparence.charger(ctx)
        Apparence.choisirTheme(Theme.SOMBRE)
        Marques.charger(ctx)
        // No server, nothing embedded: no service at all, the welcome screen shows.
        etat<Any?>("servicesBruts").value = emptyList<Service>()
        Depot.accueilAutonome = autonome
        val activite = Robolectric.buildActivity(ComponentActivity::class.java).setup().get()
        activite.setContent { JasetteTheme { App(activite) } }
        repeat(20) { shadowOf(Looper.getMainLooper()).idleFor(java.time.Duration.ofMillis(100)) }
        val vue = activite.window.decorView
        if (vue.width <= 0 || vue.height <= 0) {
            val m = ctx.resources.displayMetrics
            vue.measure(
                android.view.View.MeasureSpec.makeMeasureSpec(m.widthPixels, android.view.View.MeasureSpec.EXACTLY),
                android.view.View.MeasureSpec.makeMeasureSpec(m.heightPixels, android.view.View.MeasureSpec.EXACTLY),
            )
            vue.layout(0, 0, vue.measuredWidth, vue.measuredHeight)
        }
        val bmp = Bitmap.createBitmap(vue.width, vue.height, Bitmap.Config.ARGB_8888)
        vue.draw(Canvas(bmp))
        File(sortie!!).mkdirs()
        File(sortie, "$nom.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    @Test fun accueilChoix() { assumeTrue(sortie != null); capture("play-accueil-fr", "fr", autonome = false) }
    @Test fun accueilAutonomeFr() { assumeTrue(sortie != null); capture("play-autonome-fr", "fr", autonome = true) }
    @Test fun accueilAutonomeEn() { assumeTrue(sortie != null); capture("play-autonome-en", "en", autonome = true) }
}
