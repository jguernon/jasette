package ca.jasette.android.ui

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.tween
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.t

/**
 * « Répondre avec le contexte »: the open box itself turns into the draft —
 * « Rédaction en cours… » in small, the text written there live — then,
 * once finished, it closes up around it and flies down into the input bar
 * ([cible]: its middle, in the root), where the text is put, the keyboard
 * open and the cursor at the end (Fil.kt, Saisie).
 */
@Composable
fun CarteRedaction(id: String, cible: Float) {
    val vol = remember { Animatable(0f) }
    var centre by remember { mutableStateOf(0f) }
    val pose = Continuite.atterrissage == id
    LaunchedEffect(pose) {
        if (!pose) return@LaunchedEffect
        // A short pause on the finished text, then the flight.
        if (!P.sec) {
            kotlinx.coroutines.delay(350)
            vol.animateTo(1f, tween(560, easing = FastOutSlowInEasing))
        }
        Continuite.brouillon = id to Continuite.enCours
        Continuite.ouvert = null
        Continuite.atterrissage = null
    }
    val ecrit = Continuite.enCours
    Column(
        Modifier
            .fillMaxWidth()
            .onGloballyPositioned { if (vol.value == 0f) centre = it.positionInRoot().y + it.size.height / 2f }
            .graphicsLayer {
                val p = vol.value
                // It closes up (narrower, flatter), goes down to the field and fades into it.
                transformOrigin = TransformOrigin(0.5f, 0.5f)
                scaleX = 1f - 0.45f * p
                scaleY = 1f - 0.8f * p
                translationY = if (cible > 0f) (cible - centre) * p else 0f
                alpha = 1f - 0.85f * p * p
            }
            .carte(18.dp)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (!pose) CircularProgressIndicator(Modifier.size(14.dp), color = P.accent, strokeWidth = 2.dp)
            Text(if (pose) t("Brouillon prêt") else t("Rédaction en cours…"), color = P.accent, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
        }
        // The draft as it is written (the caret while writing).
        Text(
            if (pose) ecrit else "$ecrit▍", color = P.texteFort, fontSize = 16.sp, lineHeight = 23.sp,
            modifier = Modifier.fillMaxWidth().heightIn(max = 360.dp).verticalScroll(rememberScrollState(), reverseScrolling = true),
        )
    }
}
