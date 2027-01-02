package ca.jasette.android

import android.app.Service
import android.content.Intent
import android.os.Bundle
import android.os.IBinder
import android.telephony.PhoneNumberUtils
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.lifecycle.lifecycleScope
import ca.jasette.android.ui.JasetteTheme
import ca.jasette.android.ui.P
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

internal fun numeroSms(texte: String): String? {
    if (!texte.matches(Regex("""\+?[0-9 ().-]+"""))) return null
    return PhoneNumberUtils.stripSeparators(texte).takeIf { it.matches(Regex("""\+?[0-9]{1,20}""")) }
}

internal fun destinataireSms(intent: Intent): String? {
    val uri = intent.data ?: return null
    if (uri.scheme !in setOf("sms", "smsto", "mms", "mmsto")) return null
    return numeroSms(android.net.Uri.decode(uri.encodedSchemeSpecificPart.substringBefore('?')))
}

// An external SENDTO only prefills the composer. Never send on launch.
class RedactionSms : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (intent.action != Intent.ACTION_SENDTO) return finish()
        val numero = destinataireSms(intent).orEmpty()
        val corps = intent.getStringExtra("sms_body") ?: intent.getStringExtra(Intent.EXTRA_TEXT)
            ?: intent.data?.encodedSchemeSpecificPart?.substringAfter('?', "")?.split('&')
                ?.firstOrNull { it.startsWith("body=") }?.drop(5)?.let { android.net.Uri.decode(it) }.orEmpty()
        setContent {
            JasetteTheme {
                var dest by rememberSaveable { mutableStateOf(numero) }
                var texte by rememberSaveable { mutableStateOf(corps) }
                var envoi by remember { mutableStateOf(false) }
                var actif by remember { mutableStateOf(RoleSms.actif(this)) }
                val choix = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) {
                    actif = RoleSms.actif(this)
                    Depot.actualiserRoleSms()
                }
                var avertir by rememberSaveable { mutableStateOf(false) }
                if (avertir) ca.jasette.android.ui.AvertissementRcs({ avertir = false }) {
                    avertir = false
                    val demande = RoleSms.demande(this@RedactionSms)
                    if (demande != null) choix.launch(demande)
                    else Toast.makeText(this@RedactionSms, t("SMS non envoyé"), Toast.LENGTH_LONG).show()
                }
                Surface(Modifier.fillMaxSize(), color = P.menu) {
                    Column(Modifier.safeDrawingPadding().imePadding().verticalScroll(rememberScrollState()).padding(20.dp),
                        verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Text(t("SMS du téléphone"), color = P.texteFort, style = MaterialTheme.typography.titleLarge)
                        OutlinedTextField(dest, { dest = it }, singleLine = true, label = { Text(t("Numéro de téléphone")) })
                        OutlinedTextField(texte, { texte = it }, label = { Text(t("Message")) }, minLines = 3)
                        Button(enabled = numeroSms(dest) != null && texte.isNotBlank() && !envoi, onClick = {
                            if (!RoleSms.actif(this@RedactionSms)) {
                                avertir = true
                                return@Button
                            }
                            val address = numeroSms(dest) ?: return@Button
                            val message = texte
                            envoi = true
                            lifecycleScope.launch {
                                val ok = withContext(Dispatchers.IO) {
                                    runCatching { EnvoiTelephone.envoyer(this@RedactionSms, address, message) }.isSuccess
                                }
                                if (ok) finish() else {
                                    envoi = false
                                    Toast.makeText(this@RedactionSms, t("SMS non envoyé"), Toast.LENGTH_LONG).show()
                                }
                            }
                        }) { Text(if (actif) t("Envoyer un SMS") else t("Définir Jasette comme appli SMS par défaut")) }
                        TextButton(onClick = { finish() }) { Text(t("Annuler")) }
                    }
                }
            }
        }
    }
}

// Only Android's caller holding SEND_RESPOND_VIA_MESSAGE can request a quick reply.
class ReponseSms : Service() {
    override fun onBind(intent: Intent?): IBinder? = null
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        travailSms.execute {
            try {
                if (intent?.action != "android.intent.action.RESPOND_VIA_MESSAGE" || !RoleSms.actif(this)) return@execute
                val numero = destinataireSms(intent) ?: return@execute
                val texte = intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString() ?: return@execute
                EnvoiTelephone.envoyer(this, numero, texte, intent.abonnement())
            } catch (_: Exception) {
                avisSms(this, t("SMS non envoyé"))
            } finally {
                stopSelf(startId)
            }
        }
        return START_NOT_STICKY
    }
}
