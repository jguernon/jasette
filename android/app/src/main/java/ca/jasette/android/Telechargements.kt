package ca.jasette.android

/**
 * Should this media be requested from the bridge? Never if it is already there or already
 * requested, nor after a failure (no loop: only a gesture, opening the attachment,
 * clears the failure and requests again).
 */
fun aDemanderMedia(id: String, dejaLa: Boolean, enCours: Boolean, echoue: Boolean): Boolean =
    id.isNotEmpty() && !dejaLa && !enCours && !echoue
