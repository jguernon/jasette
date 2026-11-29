package ca.jasette.android.ui

import android.provider.Settings
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.keyframes
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import ca.jasette.android.Msg
import ca.jasette.android.emojiSeul

/*
 * A message that is just one emoji: twice as big, no bubble, and an
 * elastic "pop" (0 → 1.25 → 0.95 → 1, 420 ms) when it arrives live,
 * received or sent (quick emoji included). Never when opening the thread nor
 * for history loaded afterwards.
 */

/** The pop's duration. */
private const val DUREE_POP = 420

/** The enlargement of a lone emoji relative to the text size. */
const val ECHELLE_EMOJI_SEUL = 3f

/**
 * A thread's live arrivals: messages already there on the first pass
 * are "seen"; after that, a new (recent) last message that is just an
 * emoji gets its pop time. A send's confirmation (tmp_id → id)
 * keeps the local send's pop.
 */
class PopsEmoji {
    private val vus = HashSet<String>()
    private var pret = false
    private val debuts = HashMap<String, Long>()

    fun observer(liste: List<Msg>) {
        if (!pret) {
            if (liste.isEmpty()) return
            liste.forEach { voir(it) }
            pret = true
            return
        }
        val dernier = liste.lastOrNull() ?: return
        val neuf = dernier.id !in vus && (dernier.tmpId.isEmpty() || dernier.tmpId !in vus)
        liste.forEach { voir(it) }
        val maintenant = System.currentTimeMillis()
        // "Recent": a history catch-up when the network returns doesn't bounce.
        if (neuf && emojiSeul(dernier.text) && maintenant - dernier.time < 60_000) debuts[dernier.id] = maintenant
    }

    private fun voir(m: Msg) {
        vus += m.id
        if (m.tmpId.isNotEmpty()) vus += m.tmpId
    }

    /** The pop time of [m], if it is still running. */
    fun debut(m: Msg): Long? {
        val d = debuts[m.id] ?: debuts[m.tmpId.ifEmpty { m.id }] ?: return null
        return d.takeIf { System.currentTimeMillis() - it < DUREE_POP + 200 }
    }
}

/** The elastic pop, if [debut] is there and the system allows animations. */
@Composable
fun Modifier.popElastique(debut: Long?): Modifier {
    val ctx = LocalContext.current
    // "Remove animations": the animation scale at 0.
    val anime = remember {
        runCatching { Settings.Global.getFloat(ctx.contentResolver, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) }
            .getOrDefault(1f) > 0f
    }
    val actif = debut != null && anime
    val echelle = remember { Animatable(if (actif) 0f else 1f) }
    LaunchedEffect(actif) {
        if (actif && echelle.value < 1f) {
            echelle.animateTo(
                1f,
                keyframes {
                    durationMillis = DUREE_POP
                    1.25f at (DUREE_POP * 0.45f).toInt() using FastOutSlowInEasing
                    0.95f at (DUREE_POP * 0.72f).toInt() using FastOutSlowInEasing
                },
            )
        }
    }
    return graphicsLayer {
        scaleX = echelle.value
        scaleY = echelle.value
    }
}
