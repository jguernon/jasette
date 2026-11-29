package ca.jasette.android

import android.util.Log
import org.json.JSONObject
import java.io.BufferedWriter
import java.io.File
import java.io.OutputStreamWriter
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * A service as seen by the UI: a local bridge ([PontLocal]) or the same
 * service served by a Jasette server ([PontDistant], see Serveur.kt).
 * Like the desktop's `Pont` (src/pont.rs): the rest of the app can't tell the difference.
 */
interface Pont {
    val nom: String
    fun envoyer(commande: JSONObject)
    fun vivant(): Boolean
    fun arreter()
}

/**
 * A Go bridge (`libjasette-pont.so` or `libjasette-meta.so`), launched as a process.
 *
 * Same protocol as on desktop (src/pont.rs): one JSON command per line
 * on its standard input, one JSON news item per line on its standard output,
 * its logs on its standard error (forwarded to logcat, tag "jasette-<name>").
 *
 * [surNouvelle] is called from the reader thread; when the process ends,
 * it receives `{"ev":"pont_ferme"}`, as on desktop.
 */
class PontLocal(
    override val nom: String,
    executable: File,
    env: Map<String, String>,
    private val surNouvelle: (JSONObject) -> Unit,
) : Pont {
    private val processus: Process
    private val entree: BufferedWriter
    // Writes go through a single thread: never a wait on the UI thread.
    private val ecrivain = Executors.newSingleThreadExecutor { r -> Thread(r, "pont-$nom-entree") }
    @Volatile private var arrete = false

    init {
        val pb = ProcessBuilder(executable.path)
        pb.environment().putAll(env)
        pb.redirectErrorStream(false)
        processus = pb.start()
        entree = BufferedWriter(OutputStreamWriter(processus.outputStream, Charsets.UTF_8))

        Thread({
            try {
                processus.inputStream.bufferedReader(Charsets.UTF_8).useLines { lignes ->
                    for (ligne in lignes) {
                        if (ligne.isBlank()) continue
                        try {
                            surNouvelle(JSONObject(ligne))
                        } catch (e: Exception) {
                            Log.w("jasette-$nom", "ligne illisible du pont : ${e.message}")
                        }
                    }
                }
            } catch (e: Exception) {
                Log.w("jasette-$nom", "lecture : ${e.message}")
            }
            surNouvelle(JSONObject().put("ev", "pont_ferme"))
        }, "pont-$nom-sortie").start()

        Thread({
            try {
                processus.errorStream.bufferedReader(Charsets.UTF_8).useLines { lignes ->
                    lignes.forEach { Log.i("jasette-$nom", it) }
                }
            } catch (_: Exception) {
            }
        }, "pont-$nom-journal").start()
    }

    override fun envoyer(commande: JSONObject) {
        if (arrete) return
        val ligne = commande.toString()
        ecrivain.execute {
            try {
                entree.write(ligne)
                entree.newLine()
                entree.flush()
            } catch (e: Exception) {
                Log.w("jasette-$nom", "écriture : ${e.message}")
            }
        }
    }

    override fun vivant(): Boolean = processus.isAlive

    /** "quit", then wait a bit before forcing. */
    override fun arreter() {
        if (arrete) return
        envoyer(JSONObject().put("cmd", "quit"))
        arrete = true
        ecrivain.shutdown()
        Thread {
            try {
                ecrivain.awaitTermination(1, TimeUnit.SECONDS)
                entree.close()
                if (!processus.waitFor(3, TimeUnit.SECONDS)) processus.destroy()
            } catch (_: Exception) {
                processus.destroy()
            }
        }.start()
    }
}
