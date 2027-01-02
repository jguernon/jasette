package ca.jasette.android

import android.Manifest
import android.content.Intent
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import ca.jasette.android.ui.App
import ca.jasette.android.ui.JasetteTheme

class MainActivity : ComponentActivity() {

    private val demandeNotifs = registerForActivityResult(ActivityResultContracts.RequestPermission()) {}

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(0),
            navigationBarStyle = SystemBarStyle.dark(0),
        )
        super.onCreate(savedInstanceState)
        PontService.canaux(this)
        PontService.lancer(this)
        Depot.demarrer(this)
        if (Build.VERSION.SDK_INT >= 33) demandeNotifs.launch(Manifest.permission.POST_NOTIFICATIONS)
        lireIntent(intent)
        // The site's version.json, at most every 6 hours (never in debug).
        MiseAJour.auDemarrage(this)
        setContent { JasetteTheme { App(this); AppelIntegre.Fenetre() } }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        lireIntent(intent)
    }

    private fun lireIntent(intent: Intent?) {
        intent?.getStringExtra(EXTRA_CONV)?.let { Depot.aOuvrir = it }
    }

    override fun onStart() {
        super.onStart()
        Depot.actualiserRoleSms()
        Depot.visible = true
        // Back after « Quitter » in the service's notification: the activity
        // was kept, but the service and the store are stopped. Started again.
        if (!Depot.demarre) {
            PontService.lancer(this)
            Depot.demarrer(this)
        }
    }

    override fun onStop() {
        Depot.visible = false
        // The app goes to the background: the conversation cache is written right away.
        CacheConvs.ecrireMaintenant()
        super.onStop()
    }

    companion object {
        const val EXTRA_CONV = "conv"
    }
}
