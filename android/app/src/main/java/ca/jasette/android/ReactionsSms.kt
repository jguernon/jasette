package ca.jasette.android

/**
 * SMS has no reaction id. Keep the provider and the history intact, and
 * resolve the quoted text only in the loaded part of a one-to-one thread.
 */
internal object ReactionsSms {
    data class Action(val emoji: String, val citation: String, val retrait: Boolean)
    data class Fil(val messages: List<Msg>, val cibles: Set<String>, val originaux: Map<String, String>)

    private data class Forme(val emoji: String, val ajout: String, val retrait: String, val francais: String)
    private val formes = listOf(
        Forme("👍", "Liked", "a like", "A aimé"),
        Forme("❤️", "Loved", "a heart", "A adoré"),
        Forme("👎", "Disliked", "a dislike", "N’a pas aimé"),
        Forme("😂", "Laughed at", "a laugh", "A ri de"),
        Forme("‼️", "Emphasized", "an emphasis", "A insisté sur"),
        Forme("❓", "Questioned", "a question", "A interrogé"),
    )
    private val prefixes = buildMap {
        formes.forEach {
            put(it.ajout.lowercase(), it.emoji to false)
            put(it.francais.lowercase(), it.emoji to false)
            put("removed ${it.retrait} from", it.emoji to true)
        }
        put("removed a reaction from", "" to true)
        put("a supprimé sa réaction à", "" to true)
        put("a retiré sa réaction à", "" to true)
        put("a ajouté un rire à", "😂" to false)
        for ((mention, emoji) in listOf("j’aime" to "👍", "j’adore" to "❤️", "je n’aime pas" to "👎")) {
            for (label in listOf("un", "la mention")) {
                for (verb in listOf("ajouté", "attribué", "retiré", "supprimé")) {
                    put("a $verb $label « $mention » à", emoji to (verb == "supprimé" || verb == "retiré"))
                }
            }
        }
    }
    private val libre = Regex("""(?:(reacted|removed|a réagi avec|a retiré|a supprimé) )?([^\s]{1,64}) (?:to|from|à|de)""")
    private fun nettoyer(s: String) = s.trim { it.isWhitespace() || it == '\u200b' }

    fun decoder(texte: String): Action? {
        val s = nettoyer(texte)
        val debut = when (s.lastOrNull()) {
            '”' -> '“'
            '"' -> '"'
            '»' -> '«'
            else -> return null
        }
        // Limit work even on a long quotation containing its own quotation marks.
        val entete = s.take(128)
        var i = entete.indexOf(debut)
        while (i > 0 && i < s.lastIndex) {
            val prefixe = nettoyer(entete.substring(0, i)).replace("\u200b", "").replace(' ', ' ')
                .replace('\'', '’').lowercase()
            val action = prefixes[prefixe] ?: libre.matchEntire(prefixe)?.let {
                val emoji = it.groupValues[2]
                if (!emojiSeul(emoji)) null
                else emoji to (it.groupValues[1] in listOf("removed", "a retiré", "a supprimé"))
            }
            if (action != null) {
                val citation = nettoyer(s.substring(i + 1, s.lastIndex))
                return if (citation.isBlank()) null else Action(action.first, citation, action.second)
            }
            i = entete.indexOf(debut, i + 1)
        }
        return null
    }

    // These verbs are part of the SMS format understood by other clients.
    fun encoder(texte: String, emoji: String, retrait: Boolean): String? {
        if (texte.isBlank() || emoji.length !in 1..64 || emoji != emoji.trim() || !emojiSeul(emoji)) return null
        val forme = formes.find { it.emoji == emoji }
        val prefixe = if (retrait) "Removed ${forme?.retrait ?: "a reaction"} from"
            else forme?.ajout ?: "Reacted $emoji to"
        return "$prefixe “${texte.trim()}”"
    }

    fun apercu(texte: String): String? {
        val action = decoder(texte) ?: return null
        val icone = if (action.retrait) t("Réaction retirée") else action.emoji
        return "$icone · ${action.citation}"
    }

    fun destinataire(conv: Conv?): String? {
        if (conv == null || SmsJson.threadDe(conv.id) == null || conv.group || conv.readOnly) return null
        return numeroSms(conv.number)?.takeIf { n -> n.count { it.isDigit() } >= 7 }
    }

    fun regrouper(bruts: List<Msg>): Fil {
        val visibles = ArrayList<Msg>(bruts.size)
        val derniers = mutableMapOf<Pair<String, String>, Int>()
        val originaux = mutableMapOf<String, String>()
        for (m in bruts) {
            val sms = m.id.startsWith("sms.") || m.id.startsWith(SmsJson.PREFIXE_LOCAL) || m.local
            val confirme = !m.local && m.status in etatsFinaux
            if (sms && (confirme || m.status == "ENVOI" || m.status == "OUTGOING_SENDING") &&
                m.kind != "admin" && m.attachments.isEmpty() && m.media.isEmpty() && m.text.isNotBlank()) {
                val action = decoder(m.text)
                val index = action?.let { derniers[m.conv to it.citation] }
                if (index != null) {
                    val original = visibles[index]
                    originaux[m.id] = original.id
                    val autres = original.reactions.filterNot { it.fromMe == m.fromMe }
                    val restants = if (!action.retrait) autres + Reaction(action.emoji, m.sender, m.fromMe)
                        else original.reactions.filterNot {
                            it.fromMe == m.fromMe && (action.emoji.isEmpty() || it.emoji == action.emoji)
                        }
                    visibles[index] = original.copy(reactions = restants)
                    continue
                }
                // Only the latest identical text can be addressed unambiguously.
                if (confirme && action == null) derniers[m.conv to nettoyer(m.text)] = visibles.size
            }
            visibles.add(m)
        }
        return Fil(visibles, derniers.values.mapTo(mutableSetOf()) { visibles[it].id }, originaux)
    }

    private val etatsFinaux = setOf("INCOMING_COMPLETE", "OUTGOING_COMPLETE", "OUTGOING_DELIVERED")
}
