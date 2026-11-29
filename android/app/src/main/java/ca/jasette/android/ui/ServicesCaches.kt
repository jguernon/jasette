package ca.jasette.android.ui

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import ca.jasette.android.Marques
import ca.jasette.android.Service

/**
 * Hidden services (Settings > Accounts, « Dans la boîte de réception »; on desktop,
 * `services_caches` in reglages.json): their conversations leave the
 * inbox, the Heads, favorites and archives. Nothing is removed from the
 * marks: it is a display filter, and everything returns to its place when
 * rechecked. The service's view and search always show them; the
 * notifications continue. Device-specific, never synced.
 */
object ServicesCaches {
    var caches by mutableStateOf(emptySet<String>())
        private set
    private var charge = false

    fun charger(ctx: Context) {
        if (charge) return
        charge = true
        caches = ctx.getSharedPreferences("affichage", Context.MODE_PRIVATE)
            .getStringSet("services_caches", emptySet())?.toSet() ?: emptySet()
    }

    fun cache(s: Service): Boolean = s.cle in caches

    /**
     * The service order (their keys), chosen with the arrows of the same
     * section; empty: the default order. Applied everywhere by
     * `Depot.services` (see [Service.ordonnes]). Unlike hidden
     * services, shared between devices: it is the `ordre_services` mark
     * ([Marques.ordreServices], on desktop `ordre_services` in reglages.json).
     */
    val ordre: List<String> get() = Marques.ordreServices

    /** All services, in the user's order. */
    fun ordonnes(): List<Service> = Service.ordonnes(ordre)

    /** Swaps the places of two services in the user's order. */
    fun echanger(a: Service, b: Service) {
        val l = ordonnes().toMutableList()
        val i = l.indexOf(a)
        val j = l.indexOf(b)
        if (i < 0 || j < 0) return
        l[i] = b
        l[j] = a
        Marques.choisirOrdreServices(l.map { it.cle })
    }

    fun montrer(ctx: Context, s: Service, montre: Boolean) {
        caches = if (montre) caches - s.cle else caches + s.cle
        ctx.getSharedPreferences("affichage", Context.MODE_PRIVATE).edit()
            .putStringSet("services_caches", caches.toSet()).apply()
    }
}
