package ca.jasette.android

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.RectF
import android.graphics.Typeface
import android.os.Build
import android.text.Layout
import android.text.SpannableStringBuilder
import android.text.Spanned
import android.text.StaticLayout
import android.text.TextPaint
import android.text.TextUtils
import android.text.style.ReplacementSpan
import ca.jasette.android.ui.Morceau
import ca.jasette.android.ui.morceaux

/**
 * A reminder's text in the widget, as in the app (ui/Noms.kt, TexteNoms): the
 * names Claude writes between ⟦ and ⟧ become framed chips (a round with the
 * initial, the name in the accent color), on the dark theme's colors. A
 * widget's TextView cannot draw that (only standard spans cross to the
 * launcher), so the text is drawn here into an image, at the text's width.
 */
object WidgetTexte {
    /** The dark theme's accent (ui/Theme.kt, sombre()). */
    private const val ACCENT = 0xFF2F6BFF.toInt()
    private const val TEXTE = 0xFFC7C7CC.toInt()
    private const val TAILLE_SP = 13f
    private const val LIGNES = 3

    /** The text without its ⟦ ⟧ (for accessibility). */
    fun simple(texte: String): String =
        texte.split('\n').joinToString("\n") { l ->
            morceaux(l).joinToString("") { if (it is Morceau.Nom) it.n else (it as Morceau.Texte).t }
        }

    /** The image of [texte], [largeur] px wide, at most 3 lines (ellipsized). */
    fun image(ctx: Context, texte: String, largeur: Int): Bitmap? {
        if (largeur <= 0 || texte.isBlank()) return null
        val m = ctx.resources.displayMetrics
        val dp = m.density
        val peinture = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
            color = TEXTE
            textSize = android.util.TypedValue.applyDimension(android.util.TypedValue.COMPLEX_UNIT_SP, TAILLE_SP, m)
        }
        val sb = SpannableStringBuilder()
        texte.split('\n').forEachIndexed { i, ligne ->
            if (i > 0) sb.append('\n')
            for (morceau in morceaux(ligne)) {
                when (morceau) {
                    is Morceau.Texte -> sb.append(morceau.t)
                    is Morceau.Nom -> {
                        val debut = sb.length
                        // No break inside a name: the chip moves to the next line whole.
                        sb.append(morceau.n.replace(' ', ' '))
                        sb.setSpan(Puce(morceau.n, peinture.textSize, dp), debut, sb.length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
                    }
                }
            }
        }
        val mise = StaticLayout.Builder.obtain(sb, 0, sb.length, peinture, largeur)
            .setAlignment(Layout.Alignment.ALIGN_NORMAL)
            .setLineSpacing(2f * dp, 1f)
            .setIncludePad(false)
            .setMaxLines(LIGNES)
            .setEllipsize(TextUtils.TruncateAt.END)
            .build()
        val hauteur = mise.height.coerceAtLeast(1)
        return try {
            val bmp = Bitmap.createBitmap(largeur, hauteur, Bitmap.Config.ARGB_8888)
            mise.draw(Canvas(bmp))
            bmp
        } catch (_: Throwable) {
            null
        }
    }

    /** A name as a chip: same measurements as ui/Noms.kt's PuceNom. */
    private class Puce(val nom: String, val taille: Float, val dp: Float) : ReplacementSpan() {
        private val rond = taille * 1.15f
        private val marge = 2f * dp
        private val dehors = 1f * dp
        private val hauteur = rond + 2 * marge
        private val nomPeinture = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
            color = ACCENT
            textSize = taille * 0.95f
            typeface = if (Build.VERSION.SDK_INT >= 28) Typeface.create(Typeface.DEFAULT, 600, false) else Typeface.DEFAULT_BOLD
        }
        private val initiale = nom.firstOrNull { it.isLetterOrDigit() }?.uppercase() ?: "?"
        private val largeurNom = nomPeinture.measureText(nom)
        private val largeur = dehors + marge + rond + 5f * dp + largeurNom + 8f * dp + dehors

        override fun getSize(paint: Paint, text: CharSequence?, start: Int, end: Int, fm: Paint.FontMetricsInt?): Int {
            if (fm != null) {
                val p = paint.fontMetricsInt
                val centre = (p.ascent + p.descent) / 2f
                val haut = (centre - hauteur / 2 - dehors).toInt()
                val bas = (centre + hauteur / 2 + dehors + 0.5f).toInt()
                fm.ascent = minOf(p.ascent, haut)
                fm.top = minOf(p.top, haut)
                fm.descent = maxOf(p.descent, bas)
                fm.bottom = maxOf(p.bottom, bas)
                fm.leading = p.leading
            }
            return largeur.toInt() + 1
        }

        override fun draw(c: Canvas, text: CharSequence?, start: Int, end: Int, x: Float, top: Int, y: Int, bottom: Int, paint: Paint) {
            val centre = y + (paint.ascent() + paint.descent()) / 2f
            val cadre = RectF(x + dehors, centre - hauteur / 2, x + largeur - dehors, centre + hauteur / 2)
            val r = hauteur / 2
            val p = Paint(Paint.ANTI_ALIAS_FLAG)
            p.color = avecAlpha(ACCENT, 0.12f)
            c.drawRoundRect(cadre, r, r, p)
            p.style = Paint.Style.STROKE
            p.strokeWidth = 1f * dp
            p.color = avecAlpha(ACCENT, 0.35f)
            val trait = RectF(cadre).apply { inset(0.5f * dp, 0.5f * dp) }
            c.drawRoundRect(trait, r, r, p)
            // The round with the initial.
            p.style = Paint.Style.FILL
            p.color = ACCENT
            val cx = cadre.left + marge + rond / 2
            c.drawCircle(cx, centre, rond / 2, p)
            val lettre = TextPaint(Paint.ANTI_ALIAS_FLAG).apply {
                color = 0xFFFFFFFF.toInt()
                textSize = taille * 0.62f
                typeface = Typeface.DEFAULT_BOLD
                textAlign = Paint.Align.CENTER
            }
            c.drawText(initiale, cx, centre - (lettre.ascent() + lettre.descent()) / 2, lettre)
            // The name.
            val nx = cadre.left + marge + rond + 5f * dp
            c.drawText(nom, nx, centre - (nomPeinture.ascent() + nomPeinture.descent()) / 2, nomPeinture)
        }

        private fun avecAlpha(couleur: Int, a: Float): Int = ((a * 255).toInt() shl 24) or (couleur and 0x00FFFFFF)
    }
}
