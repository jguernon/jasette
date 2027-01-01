package ca.jasette.android.ui

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.draw.blur
import ca.jasette.android.Depot
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import ca.jasette.android.ContactsPerso
import ca.jasette.android.Langue
import ca.jasette.android.Marques
import java.io.File
import java.util.UUID
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Same compact wire format as desktop and iOS. The image is a private, versioned attachment. */
data class CustomMood(
    val sent: Long = 0x326aff,
    val received: Long = 0x303034,
    val opacity: Int = 70,
    val blur: Int = 0,
    val white: Boolean = false,
    val token: String = "-",
) {
    val key get() = token.takeUnless { it == "-" }?.let { "@mood/$it" }
    val id get() = "c1:${sent.toString(16).padStart(6,'0')}:${received.toString(16).padStart(6,'0')}:$opacity:$blur:${if (white) "w" else "b"}:$token"
    val base get() = if (white) Color.White else Color.Black
    fun mood() = Mood(id,"Sur mesure","Custom",sent,sent,ink(sent),received,0,0,this)
    companion object {
        private val pattern = Regex("c1:([0-9a-f]{6}):([0-9a-f]{6}):([0-9]{1,3}):([0-9]{1,2}):([wb]):(-|[0-9a-f]{32})")
        fun parse(id: String?): CustomMood? {
            val p = pattern.matchEntire(id ?: return null)?.groupValues ?: return null
            return CustomMood(p[1].toLong(16),p[2].toLong(16),p[3].toInt(),p[4].toInt(),p[5]=="w",p[6])
                .takeIf { it.opacity <= 100 && it.blur <= 30 }
        }
        fun ink(rgb: Long): Long = if (couleur(rgb).luminance() > 0.17912878f) 0 else 0xffffff
    }
}

private fun prepareWallpaper(context: Context, uri: Uri, token: String): File {
    val resolver = context.contentResolver
    val image = if (Build.VERSION.SDK_INT >= 28) {
        ImageDecoder.decodeBitmap(ImageDecoder.createSource(resolver, uri)) { decoder, info, _ ->
            decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
            val max = maxOf(info.size.width,info.size.height)
            if (max > 1920) decoder.setTargetSize((info.size.width * 1920L / max).toInt().coerceAtLeast(1),
                (info.size.height * 1920L / max).toInt().coerceAtLeast(1))
        }
    } else {
        val opts = BitmapFactory.Options().apply { inJustDecodeBounds = true; inSampleSize = 1 }
        resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it,null,opts) }
        opts.inJustDecodeBounds = false
        while (maxOf(opts.outWidth,opts.outHeight)/opts.inSampleSize > 1920) opts.inSampleSize *= 2
        requireNotNull(resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it,null,opts) })
    }
    val file = File(File(context.filesDir,"wallpapers").apply { mkdirs() }, "$token.jpg")
    file.outputStream().use { check(image.compress(Bitmap.CompressFormat.JPEG,88,it)) }
    return file
}

// RenderScript is used only for the small, cached background, including on API 26–30.
@Suppress("DEPRECATION")
internal fun loadWallpaper(context: Context, path: String, blur: Int): Bitmap? {
    val opts = BitmapFactory.Options().apply { inJustDecodeBounds = true; inSampleSize = 1 }
    BitmapFactory.decodeFile(path,opts)
    opts.inJustDecodeBounds = false
    while (maxOf(opts.outWidth,opts.outHeight)/opts.inSampleSize > (if (blur == 0) 1920 else 640)) opts.inSampleSize *= 2
    val bmp = BitmapFactory.decodeFile(path,opts) ?: return null
    if (blur == 0) return bmp
    val rs = android.renderscript.RenderScript.create(context)
    val input = android.renderscript.Allocation.createFromBitmap(rs,bmp)
    val output = android.renderscript.Allocation.createTyped(rs,input.type)
    val filter = android.renderscript.ScriptIntrinsicBlur.create(rs,android.renderscript.Element.U8_4(rs))
    return try {
        filter.setRadius(blur * 25f / 30f)
        filter.setInput(input)
        filter.forEach(output)
        Bitmap.createBitmap(bmp.width,bmp.height,Bitmap.Config.ARGB_8888).also { output.copyTo(it) }
    } finally {
        filter.destroy()
        output.destroy()
        input.destroy()
        rs.destroy()
    }
}

@Composable
internal fun MoodWallpaper(value: CustomMood?, modifier: Modifier, preview: File? = null) {
    if (value == null) return
    val ctx = LocalContext.current.applicationContext
    val photo = value.key?.let { Marques.contactsPerso[it]?.photo }
    val connection = Depot.connexionServeur()
    Box(modifier.background(value.base)) {
        if (value.opacity == 0 || value.key == null) return@Box
        // Resolve asynchronously even when the mark was restored before its photo was downloaded.
        val source = preview?.path ?: photo ?: return@Box
        key(source, connection) {
            val softwareBlur = if (Build.VERSION.SDK_INT < 31) value.blur else 0
            val image by produceState<Bitmap?>(null, softwareBlur) {
                if (softwareBlur > 0) delay(85)
                for (attempt in 0..3) {
                    val result = withContext(Dispatchers.IO) {
                        val path = preview?.path ?: ContactsPerso.photoLocale(source)
                            ?: runCatching { connection?.prendrePhoto(source) }.getOrNull()
                        path?.let {
                            runCatching { loadWallpaper(ctx, it, softwareBlur) }.getOrNull()
                                ?: if (softwareBlur > 0) loadWallpaper(ctx, it, 0) else null
                        }
                    }
                    if (result != null) {
                        this.value = result
                        break
                    }
                    if (attempt < 3) delay(750L shl attempt)
                }
            }
            image?.let {
                val layer = Modifier.fillMaxSize()
                Image(it.asImageBitmap(), null,
                    if (Build.VERSION.SDK_INT >= 31 && value.blur > 0) layer.blur(value.blur.dp) else layer,
                    contentScale = ContentScale.Crop, alpha = value.opacity / 100f)
            }
        }
    }
}

internal fun moodText(fr: String, en: String) = if (Langue.anglais) en else fr

@Composable
internal fun CustomMoodControls(
    value: CustomMood, change: (CustomMood) -> Unit, scope: kotlinx.coroutines.CoroutineScope,
    onPhoto: (File?) -> Unit, onBusy: (Boolean) -> Unit, failed: (Boolean) -> Unit,
) {
    val ctx = LocalContext.current.applicationContext

    val picker = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri ->
        if (uri != null) scope.launch {
            onBusy(true)
            failed(false)
            val token = UUID.randomUUID().toString().replace("-","")
            val file = withContext(Dispatchers.IO) { runCatching { prepareWallpaper(ctx,uri,token) }.getOrNull() }
            if (file == null) failed(true) else {
                onPhoto(file)
                change(value.copy(token=token))
            }
            onBusy(false)
        }
    }
    var second by remember { mutableStateOf(false) }
    val color = if (second) value.received else value.sent
    Column(Modifier.fillMaxWidth()) {
        Row(Modifier.fillMaxWidth().padding(bottom = 10.dp), verticalAlignment = Alignment.CenterVertically) {
            Button(onClick = { picker.launch("image/*") }, modifier = Modifier.weight(1f),
                colors = ButtonDefaults.buttonColors(containerColor = P.accentPlein, contentColor = P.surAccent)) {
                Text(moodText("Fond d’écran", "Wallpaper"))
            }
            if (value.key != null) TextButton(onClick = {
                change(value.copy(token = "-")); onPhoto(null); failed(false)
            }) { Text(moodText("Retirer", "Remove"), color = P.texteFort) }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            listOf(value.sent,value.received).forEachIndexed { i, rgb ->
                val active = (i == 1) == second
                Surface(modifier = Modifier.weight(1f).clickable { second = i == 1 },
                    shape = forme(16.dp), color = couleur(rgb), contentColor = couleur(CustomMood.ink(rgb)),
                    border = if (active) androidx.compose.foundation.BorderStroke(2.dp,P.texteFort) else null) {
                    Column(Modifier.padding(12.dp)) {
                        Text(if (i == 0) moodText("Bulle 1 · Envoi","Bubble 1 · Sent") else moodText("Bulle 2 · Réception","Bubble 2 · Received"),fontSize=13.sp)
                        Text("#"+rgb.toString(16).padStart(6,'0').uppercase(),fontSize=12.sp)
                    }
                }
            }
        }
        fun update(rgb: Long) = change(if (second) value.copy(received=rgb) else value.copy(sent=rgb))
        @Composable fun control(label:String, n:Int, max:Int, apply:(Int)->Unit) {
            Row(verticalAlignment=Alignment.CenterVertically) {
                Text(label,Modifier.width(74.dp),color=P.texteFort,fontSize=14.sp)
                Slider(n.toFloat(), { apply(it.toInt()) }, Modifier.weight(1f), valueRange=0f..max.toFloat())
                Text(if (max==100) "$n%" else n.toString(),Modifier.width(43.dp),color=P.texteFort,fontSize=13.sp)
            }
        }
        listOf(moodText("Rouge","Red"),moodText("Vert","Green"),moodText("Bleu","Blue")).forEachIndexed { i,label ->
            val shift = 16 - 8*i
            control(label, (color shr shift).toInt() and 255,255) {
                update((color and (255L shl shift).inv()) or (it.toLong() shl shift))
            }
        }
        Row(horizontalArrangement=Arrangement.spacedBy(10.dp)) {
            listOf(moodText("Noir","Black"),moodText("Blanc","White")).forEachIndexed { i,label ->
                FilterChip(selected=value.white==(i==1),onClick={ change(value.copy(white=i==1)) },label={ Text(label) })
            }
        }
        if (value.key != null) {
            control(moodText("Opacité","Opacity"),value.opacity,100) { change(value.copy(opacity=it)) }
            control(moodText("Flou","Blur"),value.blur,30) { change(value.copy(blur=it)) }
        }
    }
}
