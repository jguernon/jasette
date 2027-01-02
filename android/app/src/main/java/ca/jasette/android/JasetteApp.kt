package ca.jasette.android

import android.app.Application
import android.content.res.Configuration

/** The application: nothing but the entry point (state lives in [Depot]). */
class JasetteApp : Application() {
    override fun onConfigurationChanged(newConfig: Configuration) {
        super.onConfigurationChanged(newConfig)
        ca.jasette.android.ui.Apparence.refreshColors(this)
    }

    override fun onCreate() {
        super.onCreate()
        Langue.charger(this)
        ca.jasette.android.ui.chargerIconeApp(this)
        Raccourcis.initialiser(this)
        WidgetHead.initialiser(this)
        WidgetRappels.initialiser(this)
        Marques.charger(this)
        RegroupementAuto.charger(this)
        Notes.charger(this)
        Musique.charger(this)
        Prive.charger(this)
        CacheMarques.charger(this)
        Apercus.charger(this)
        ca.jasette.android.ui.Apparence.charger(this)
        MiseAJour.charger(this)
    }
}
