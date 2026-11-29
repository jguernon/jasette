package ca.jasette.android

import android.os.Bundle
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import ca.jasette.android.ui.EcranPrive
import ca.jasette.android.ui.JasetteTheme

/**
 * The Private view, opened by the padlock launcher (`.LanceurPrive`, enabled
 * only when the Private list is). A separate task (taskAffinity):
 * the normal icon never brings it back. FLAG_SECURE: no screenshot, no
 * preview in recent apps. It relocks as soon as it goes to the
 * background, and after 1 minute without touching the screen ([Prive.expiree]).
 */
class PriveActivity : ComponentActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(0),
            navigationBarStyle = SystemBarStyle.dark(0),
        )
        super.onCreate(savedInstanceState)
        window.setFlags(WindowManager.LayoutParams.FLAG_SECURE, WindowManager.LayoutParams.FLAG_SECURE)
        PontService.canaux(this)
        PontService.lancer(this)
        Depot.demarrer(this)
        setContent { JasetteTheme { EcranPrive(this) } }
    }

    override fun onStart() {
        super.onStart()
        Depot.visible = true
    }

    override fun onUserInteraction() {
        super.onUserInteraction()
        Prive.toucher()
    }

    override fun onStop() {
        Depot.visible = false
        Prive.verrouiller()
        CacheConvs.ecrireMaintenant()
        super.onStop()
    }
}
