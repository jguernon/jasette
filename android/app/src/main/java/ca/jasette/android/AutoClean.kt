package ca.jasette.android

import androidx.compose.runtime.mutableStateMapOf
import org.json.JSONObject
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/** Only the server runs the schedule. A local countdown never triggers deletion. */
data class AutoCleanState(
    val conversation: String,
    val supported: Boolean,
    val minutes: Int,
    val keepFlagged: Boolean,
    val flags: Set<String>,
    val last: Long,
    val next: Long,
    val busy: Boolean,
    val error: String,
    val removed: Set<String>,
) {
    val flagAvailable get() = supported && !busy

    /** Only filter server-confirmed removals in this conversation. */
    fun keep(message: Msg) = message.local || message.conv != conversation || message.id !in removed

    companion object {
        val intervals = listOf(0, 5, 15, 30, 60, 360, 720, 1440, 2880, 10080, 43200)

        fun parse(v: JSONObject, service: Service): AutoCleanState {
            fun ids(field: String): Set<String> {
                val a = v.optJSONArray(field) ?: return emptySet()
                return buildSet {
                    for (i in 0 until a.length()) {
                        val id = a.opt(i) as? String ?: continue
                        if (id.isNotEmpty()) add(if (id.startsWith(service.prefixe)) id else service.prefixe + id)
                    }
                }
            }
            return AutoCleanState(
                v.optString("conv"), v.optBoolean("supported"), v.optInt("minutes"), v.optBoolean("keep_flagged", true),
                ids("flags"), v.optLong("last"), v.optLong("next"), v.optBoolean("busy"),
                v.optString("error"), ids("removed"),
            )
        }
    }
}

fun autoCleanInterval(minutes: Int, en: Boolean = Langue.anglais): String = when {
    minutes <= 0 -> if (en) "Off" else "Désactivé"
    minutes == 1440 -> "24 h"
    minutes % 1440 == 0 -> "${minutes / 1440} " + if (en) "days" else "jours"
    minutes % 60 == 0 -> "${minutes / 60} h"
    minutes > 60 -> "${minutes / 60} h ${minutes % 60} min"
    else -> "$minutes min"
}

fun autoCleanDate(millis: Long): String =
    SimpleDateFormat("dd-MM-yyyy HH:mm", Locale.ROOT).format(Date(millis))

fun autoCleanError(code: String, en: Boolean = Langue.anglais): String = when (code) {
    "" -> ""
    "offline" -> if (en) "Connect to your Jasette server." else "Connecte-toi à ton serveur Jasette."
    "unsupported" -> if (en) "This conversation does not support Auto-clean." else "Auto-clean indisponible pour cette conversation."
    "timeout" -> if (en) "No reply. Check your server connection and version." else "Aucune réponse. Vérifie la connexion et la version du serveur."
    "busy" -> if (en) "Cleanup in progress." else "Nettoyage en cours."
    "invalid" -> if (en) "Invalid settings." else "Réglages invalides."
    else -> if (en) "Cleanup incomplete. Check your service connection." else "Nettoyage incomplet. Vérifie la connexion au service."
}

object AutoClean {
    val states = mutableStateMapOf<String, AutoCleanState>()
    val errors = mutableStateMapOf<String, String>()
    val pending = mutableStateMapOf<String, JSONObject>()

    fun clear(service: Service? = null) {
        for (map in listOf(states, errors, pending)) {
            map.keys.toList().filter { service == null || Service.de(it) == service }.forEach { map.remove(it) }
        }
    }

    fun request(conv: String) = send(conv, JSONObject().put("action", "get"))

    fun schedule(conv: String, minutes: Int, keep: Boolean) {
        if (minutes !in AutoCleanState.intervals || states[conv]?.supported != true) return
        send(conv, JSONObject().put("action", "set").put("minutes", minutes).put("keep_flagged", keep))
    }

    fun toggle(m: Msg) {
        val state = states[m.conv] ?: return
        if (!state.flagAvailable || m.local || m.id.isBlank()) return
        send(m.conv, JSONObject().put("action", "flag").put("id", m.id.removePrefix(Service.de(m.conv).prefixe))
            .put("flagged", m.id !in state.flags))
    }

    private fun send(conv: String, command: JSONObject) {
        if (pending.containsKey(conv)) return
        val service = Service.de(conv)
        command.put("cmd", "auto_clean").put("conv", conv.removePrefix(service.prefixe))
        val frame = JSONObject().put("svc", service.cle).put("cmd", command)
        errors.remove(conv)
        if (!Depot.sendAutoClean(service, frame)) {
            errors[conv] = "offline"
            return
        }
        pending[conv] = command
        android.os.Handler(android.os.Looper.getMainLooper()).postDelayed({
            if (pending[conv] === command) {
                pending.remove(conv)
                errors[conv] = "timeout"
            }
        }, 10_000)
    }

    fun receive(v: JSONObject, service: Service) {
        val conv = v.chaine("conv")
        if (conv.isEmpty() || Service.de(conv) != service) return
        val state = AutoCleanState.parse(v, service)
        states[conv] = state
        pending.remove(conv)
        errors.remove(conv)
        if (state.removed.isNotEmpty()) {
            Depot.messages[conv]?.let { before ->
                val after = before.filter(state::keep)
                if (before.size != after.size) {
                    Depot.messages[conv] = after
                    CacheConvs.noterFil(conv)
                }
            }
            RechercheMessages.forgetRemoved(conv, state.removed)
        }
    }
}
