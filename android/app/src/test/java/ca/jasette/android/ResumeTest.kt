package ca.jasette.android

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** The friendly preview line (Resume.kt): the same cases as the desktop's src/resume.rs. */
class ResumeTest {
    private fun fr(t: String, moi: Boolean = false) = Resume.texte(t, moi, false, anglais = false)
    private fun en(t: String, moi: Boolean = false) = Resume.texte(t, moi, false, anglais = true)

    @Test
    fun pieces() {
        assertEquals("📷 Vous avez reçu une photo", fr("📷 Photo"))
        assertEquals("📷 Vous avez envoyé une photo", fr("📷 Photo", true))
        assertEquals("📷 You sent a photo", en("📷 Photo", true))
        assertEquals("📷 Vous avez reçu 3 photos", fr("📷 3 photos"))
        assertEquals("🎥 You received 2 videos", en("🎬 2 vidéos"))
        assertEquals("🎞️ Vous avez reçu un GIF", fr("GIF"))
        assertEquals("🩷 Vous avez envoyé un autocollant", fr("Autocollant", true))
        assertEquals("🎤 Vous avez reçu un message vocal", fr("🎤 Voice message"))
        assertEquals("📎 Vous avez reçu un fichier", fr("📎 Pièce jointe"))
        assertEquals("📎 You received a file", en("📎 Attachment"))
        assertEquals("📎 Vous avez reçu un fichier · rapport.pdf", fr("📎 rapport.pdf"))
        assertEquals("📞 Vous avez passé un appel", fr("📞 Appel", true))
        assertEquals("📊 Vous avez reçu un sondage · On mange où ?", fr("📊 Sondage : On mange où ?\n• Ici\n• Là"))
        assertEquals("📍 Vous avez reçu une position · Café Névé", fr("📍 Café Névé\nhttps://maps.google.com/?q=45.5,-73.6"))
        assertEquals("📍 on se voit là", fr("📍 on se voit là"))
    }

    @Test
    fun snapchat() {
        assertEquals("📷 Vous avez reçu une photo ou une vidéo", fr(Snapchat.TEXTE_MEDIA))
        assertEquals("📷 Vous avez reçu une photo ou une vidéo", fr("📷 Snapchat media — open Snapchat to see it"))
        assertEquals("📷 Vous avez reçu une photo", Resume.conversation("", false, snapchat = true, anglais = false))
        assertEquals("📷 Photo", Resume.canonique("", listOf("" to "x"), "", snapchat = true))
        assertEquals("🎬 Vidéo", Resume.canonique("", listOf("application/octet-stream" to "snapchat-1.mp4"), "", snapchat = true))
    }

    @Test
    fun liens() {
        val cas = listOf(
            "https://www.facebook.com/reel/123456" to "🎬 Vous avez reçu un Reel Facebook",
            "https://fb.watch/abc/" to "🎬 Vous avez reçu un Reel Facebook",
            "https://www.facebook.com/share/p/1AbC/" to "🔗 Vous avez reçu une publication Facebook",
            "https://www.instagram.com/reel/C1x2y3/?igsh=abc" to "🎬 Vous avez reçu un Reel Instagram",
            "https://www.instagram.com/p/C1x2y3/" to "🖼️ Vous avez reçu une publication Instagram",
            "https://youtu.be/dQw4w9WgXcQ" to "▶️ Vous avez reçu une vidéo YouTube",
            "https://youtube.com/shorts/abc" to "▶️ Vous avez reçu un Short YouTube",
            "https://vm.tiktok.com/ZM123/" to "🎵 Vous avez reçu un TikTok",
            "https://x.com/jack/status/20" to "🐦 Vous avez reçu une publication X",
            "https://www.reddit.com/r/rust/comments/abc/" to "🔗 Vous avez reçu une publication Reddit",
            "https://open.spotify.com/track/abc" to "🎧 Vous avez reçu un lien Spotify",
            "https://maps.app.goo.gl/abc" to "📍 Vous avez reçu un lieu",
            "https://www.lapresse.ca/actualites/article.php" to "🔗 Vous avez reçu un lien · lapresse.ca",
        )
        for ((u, attendu) in cas) assertEquals(u, attendu, fr(u))
        assertEquals("🎬 You sent an Instagram Reel", en("https://www.instagram.com/reel/x/", true))
        assertEquals("regarde ça youtube.com !", fr("regarde ça https://www.youtube.com/watch?v=abc !"))
        assertEquals("🚫 Message removed", en("🚫 Message retiré"))
        assertNull(Resume.reconnaitre("bonjour"))
    }

    @Test
    fun canonique() {
        assertEquals("salut", Resume.canonique("salut", listOf("image/jpeg" to ""), "", false))
        assertEquals("📷 3 photos", Resume.canonique("", List(3) { "image/jpeg" to "" }, "", false))
        assertEquals("GIF", Resume.canonique("", listOf("image/gif" to ""), "", false))
        assertEquals("Autocollant", Resume.canonique("", listOf("image/png" to "autocollant"), "", false))
        assertEquals("🎤 Message vocal", Resume.canonique("", listOf("audio/ogg" to ""), "", false))
        assertEquals("📎 Fichier", Resume.canonique("", listOf("application/pdf" to ""), "", false))
        assertEquals("📎 2 fichiers", Resume.canonique("", listOf("application/pdf" to "a", "image/png" to ""), "", false))
        assertEquals("📷 Photo", Resume.canonique("", listOf("" to "photo.HEIC"), "", false))
    }

    @Test
    fun reponses() {
        fun fr(t: String, moi: Boolean) = Resume.texte(t, moi, anglais = false)
        assertEquals("↪ 🔗 C'est drole", fr("↪ « facebook.com »\nC'est drole", true))
        assertEquals("↪ 🔗 Oui", fr("↪ Stéphanie : instagram.com/reel/abc…\nOui", false))
        assertEquals("↪ 🔗 Oui", fr("↪ Stéphanie : https://exemple.com/x\nOui", false))
        assertEquals("↪ 🎤 Je t'ai entendu", fr("↪ Vous : 🎤 Message vocal\nJe t'ai entendu", false))
        assertEquals("↪ 📷 Belle", fr("↪ Vous : 📷 Photo\nBelle", false))
        assertEquals("↪ 🎥 Wow", fr("↪ Alice : 🎬 Vidéo\nWow", false))
        assertEquals("↪ Chez moi", fr("↪ Alice : On mange où ?\nChez moi", false))
        assertEquals("↪ 📷 Vous avez envoyé une photo", fr("↪ Alice : salut\n📷 Photo", true))
        assertEquals("↪ seul", fr("↪ seul", false))
    }
}
