package ca.jasette.android

import ca.jasette.android.ui.Assistant
import org.junit.Assert.*
import org.junit.Test

class AssistantsTest {
    @Test fun lienDot() {
        val texte = "🐇 Source : [Wikipédia](https://fr.wikipedia.org/wiki/Lapin)."
        val rendu = ca.jasette.android.ui.annoterLiens(androidx.compose.ui.text.AnnotatedString(texte),
            Liens.trouver(texte), androidx.compose.ui.text.TextLinkStyles(), true) {}
        assertEquals("🐇 Source : Wikipédia.", rendu.text)
        val lien = rendu.getLinkAnnotations(0, rendu.length).single()
        assertEquals("Wikipédia", rendu.text.substring(lien.start, lien.end))
        assertEquals("https://fr.wikipedia.org/wiki/Lapin", (lien.item as androidx.compose.ui.text.LinkAnnotation.Clickable).tag)
    }

    @Test fun destinationsNatives() {
        assertEquals("https://chatgpt.com/dots", Assistant.DOT.lienNatif(Assistant.DOT.paquets.single()))
        assertEquals("https://grok.com/bot", Assistant.GROK.lienNatif("ai.x.grok"))
        assertEquals("com.facebook.aura", Assistant.MUSE.paquets.first())
        assertNull(Assistant.MUSE.lienNatif("com.facebook.aura"))
        assertNull(Assistant.DOT.lienNatif("com.android.chrome"))
        assertTrue(Assistant.CLAUDE.paquets.isEmpty())
    }

    @Test fun visagesEtBadges() {
        for (a in listOf(Assistant.MUSE, Assistant.DOT, Assistant.GROK)) {
            assertEquals(a, Assistant.profil(a.fil))
            assertNotEquals(a.logo, a.visage)
            assertEquals(a.logo, ca.jasette.android.ui.iconeConv(a.fil, Service.CLAUDE))
        }
        assertNull(Assistant.profil("y:claude"))
        assertNull(Assistant.profil("m:assistant:dots"))
    }

    @Test fun raccourcisExternes() {
        assertEquals(Assistant.GROK, Assistant.externe("y:assistant:grok-bot"))
        assertEquals(Assistant.MUSE, Assistant.externe("y:assistant:muse"))
        for (id in listOf("y:assistant:dots", "y:claude", "w:muse", "k:bot", "y:grok"))
            assertNull(Assistant.externe(id))
    }

    @Test fun catalogueFerme() {
        var ids = emptySet<String>()
        for (a in Assistant.entries) {
            assertTrue(a.url.startsWith("https://"))
            ids = a.basculer(ids)
        }
        assertEquals(setOf("DOT", "GROK", "MUSE", "CLAUDE"), ids)
        assertEquals(setOf("DOT", "MUSE", "CLAUDE"), Assistant.GROK.basculer(ids))
    }
}
