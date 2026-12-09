package app.automan.companion

import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Typeface
import android.text.Layout
import android.text.SpannableString
import android.text.SpannableStringBuilder
import android.text.Spanned
import android.text.style.BackgroundColorSpan
import android.text.style.ForegroundColorSpan
import android.text.style.LeadingMarginSpan
import android.text.style.LineBackgroundSpan
import android.text.style.QuoteSpan
import android.text.style.RelativeSizeSpan
import android.text.style.StrikethroughSpan
import android.text.style.StyleSpan
import android.text.style.TypefaceSpan
import android.text.style.URLSpan
import android.text.util.Linkify
import org.commonmark.ext.gfm.strikethrough.Strikethrough
import org.commonmark.ext.gfm.strikethrough.StrikethroughExtension
import org.commonmark.ext.gfm.tables.TableBlock
import org.commonmark.ext.gfm.tables.TableCell
import org.commonmark.ext.gfm.tables.TableRow
import org.commonmark.ext.gfm.tables.TablesExtension
import org.commonmark.node.AbstractVisitor
import org.commonmark.node.Block
import org.commonmark.node.BlockQuote
import org.commonmark.node.BulletList
import org.commonmark.node.Code
import org.commonmark.node.CustomBlock
import org.commonmark.node.CustomNode
import org.commonmark.node.Emphasis
import org.commonmark.node.FencedCodeBlock
import org.commonmark.node.HardLineBreak
import org.commonmark.node.Heading
import org.commonmark.node.HtmlBlock
import org.commonmark.node.HtmlInline
import org.commonmark.node.Image
import org.commonmark.node.IndentedCodeBlock
import org.commonmark.node.Link
import org.commonmark.node.ListBlock
import org.commonmark.node.ListItem
import org.commonmark.node.Node
import org.commonmark.node.OrderedList
import org.commonmark.node.Paragraph
import org.commonmark.node.SoftLineBreak
import org.commonmark.node.StrongEmphasis
import org.commonmark.node.Text
import org.commonmark.node.ThematicBreak
import org.commonmark.parser.Parser

/**
 * Automan's reply to a task (the model's summary) in Markdown, as desktop
 * Automan shows it (apps/desktop/ui/threadview.go, replyItem): parsed with
 * commonmark-java, with GFM's strikethrough (two tildes) and tables, and
 * drawn as spans on one TextView in Look's colors. HTML shows as text.
 */
object Markdown {
    private val parser: Parser = Parser.builder()
        .extensions(listOf(StrikethroughExtension.builder().requireTwoTildes(true).build(), TablesExtension.create()))
        .build()

    /** The reply as spans, for a TextView with LinkMovementMethod and look.accent as its link color. */
    fun spans(look: Look, md: String): CharSequence = Spans(look).render(parser.parse(md))

    /** The reply's words without Markdown, on one line: the pill and schedules' runs. */
    fun line(md: String): String {
        val sb = StringBuilder()
        parser.parse(md).accept(object : AbstractVisitor() {
            override fun visit(text: Text) { sb.append(text.literal) }
            override fun visit(code: Code) { sb.append(code.literal) }
            override fun visit(html: HtmlInline) { sb.append(html.literal) }
            override fun visit(html: HtmlBlock) { sb.append(' ').append(html.literal) }
            override fun visit(code: FencedCodeBlock) { sb.append(' ').append(code.literal) }
            override fun visit(code: IndentedCodeBlock) { sb.append(' ').append(code.literal) }
            override fun visit(br: SoftLineBreak) { sb.append(' ') }
            override fun visit(br: HardLineBreak) { sb.append(' ') }
            override fun visitChildren(parent: Node) {
                if (parent is Block || parent is TableCell) sb.append(' ')
                super.visitChildren(parent)
            }
        })
        return sb.trim().replace(Regex("\\s+"), " ")
    }

    /** Whether a link may open: the web and mail only, nothing that starts an app or reads a file. */
    internal fun opens(url: String): Boolean {
        val scheme = url.substringBefore(':', "").lowercase()
        return scheme == "http" || scheme == "https" || scheme == "mailto"
    }
}

private const val EXCL = Spanned.SPAN_EXCLUSIVE_EXCLUSIVE

private class Spans(private val look: Look) : AbstractVisitor() {
    private val out = SpannableStringBuilder()
    private val em = look.sp(Look.BODY)
    private val codeFill = (look.ink and 0x00ffffff) or 0x12000000
    private val blockFill = (look.ink and 0x00ffffff) or 0x0a000000

    // Where the next block goes: whether it starts a new one already, and
    // whether blocks sit apart (not in a tight list's items).
    private var atStart = true
    private var tight = false
    private var margin = 0 // the leading margin of lists and quotes around what is added
    private var depth = 0 // lists inside lists
    private var inLink = false

    fun render(doc: Node): CharSequence {
        doc.accept(this)
        var end = out.length
        while (end > 0 && out[end - 1] == '\n') end--
        out.delete(end, out.length)
        return out
    }

    // A new line for the next block, with half a line's room above it
    // unless it is the next item of a tight list.
    private fun block(gap: Boolean = !tight) {
        if (out.isEmpty() || atStart) return
        if (out[out.length - 1] != '\n') out.append('\n')
        if (gap) room(0.5f)
        atStart = true
    }

    private fun room(size: Float) {
        val s = out.length
        out.append('\n')
        out.setSpan(RelativeSizeSpan(size), s, out.length, EXCL)
    }

    private fun add(s: CharSequence) {
        out.append(s)
        if (s.isNotEmpty()) atStart = false
    }

    private fun span(start: Int, vararg spans: Any) {
        if (start < out.length) spans.forEach { out.setSpan(it, start, out.length, EXCL) }
    }

    // A margin span set where its block starts, so that it comes before the
    // spans of what it holds and draws its margin outside theirs; it grows
    // with what is added until close.
    private fun open(span: Any): () -> Unit {
        val s = out.length
        out.setSpan(span, s, s, Spanned.SPAN_INCLUSIVE_INCLUSIVE)
        return { if (s < out.length) out.setSpan(span, s, out.length, EXCL) else out.removeSpan(span) }
    }

    override fun visit(p: Paragraph) {
        block()
        visitChildren(p)
    }

    override fun visit(h: Heading) {
        block()
        val s = out.length
        visitChildren(h)
        val size = when (h.level) {
            1 -> 1.33f
            2 -> 1.2f
            3 -> 1.07f
            else -> 1f
        }
        span(s, RelativeSizeSpan(size), StyleSpan(Typeface.BOLD))
        if (h.level == 6) span(s, ForegroundColorSpan(look.ink3))
    }

    override fun visit(q: BlockQuote) {
        block()
        val s = out.length
        val was = tight
        val stripe = look.dp(3)
        val gap = look.dp(10)
        val close = open(QuoteSpan(look.line2, stripe, gap))
        tight = false
        margin += stripe + gap
        visitChildren(q)
        margin -= stripe + gap
        tight = was
        close()
        span(s, ForegroundColorSpan(look.ink2))
    }

    override fun visit(list: BulletList) = items(list) { "•◦▪"[(depth - 1) % 3].toString() }

    override fun visit(list: OrderedList) {
        var n = list.markerStartNumber ?: 1
        val delim = list.markerDelimiter ?: "."
        items(list) { "${n++}$delim" }
    }

    private fun items(list: ListBlock, marker: () -> String) {
        block()
        val was = tight
        val indent = (em * 1.6f).toInt()
        tight = list.isTight
        depth++
        margin += indent
        var item = list.firstChild
        while (item != null) {
            if (item is ListItem) {
                block()
                val close = open(Marker(marker(), indent, look.ink3))
                visitChildren(item)
                close()
            }
            item = item.next
        }
        margin -= indent
        depth--
        tight = was
        atStart = false
    }

    override fun visit(code: FencedCodeBlock) = codeBlock(code.literal)

    override fun visit(code: IndentedCodeBlock) = codeBlock(code.literal)

    // On a tinted band as wide as the text, monospaced, with room around it.
    private fun codeBlock(literal: String) {
        block()
        val s = out.length
        room(0.5f)
        out.append(literal.trimEnd('\n'))
        out.append('\n')
        room(0.5f)
        out.setSpan(Band(blockFill, margin), s, out.length, EXCL)
        out.setSpan(LeadingMarginSpan.Standard(look.dp(12)), s, out.length, EXCL)
        out.setSpan(TypefaceSpan("monospace"), s, out.length, EXCL)
        out.setSpan(RelativeSizeSpan(0.875f), s, out.length, EXCL)
        atStart = false
    }

    override fun visit(html: HtmlBlock) {
        block()
        add(html.literal.trimEnd('\n'))
    }

    override fun visit(br: ThematicBreak) {
        block()
        val s = out.length
        add(" ")
        span(s, Rule(look.line2, look.dp(1), margin))
    }

    override fun visit(b: CustomBlock) {
        if (b !is TableBlock) return visitChildren(b)
        block()
        rows(b)
        atStart = false
    }

    // A table's row a line, its cells apart by a bar, the head in bold.
    private fun rows(node: Node) {
        var c = node.firstChild
        while (c != null) {
            if (c is TableRow) {
                if (out.isNotEmpty() && out[out.length - 1] != '\n') out.append('\n')
                var cell = c.firstChild
                while (cell != null) {
                    if (cell.previous != null) {
                        val s = out.length
                        out.append("  │  ")
                        span(s, ForegroundColorSpan(look.line2))
                    }
                    val s = out.length
                    visitChildren(cell)
                    if ((cell as? TableCell)?.isHeader == true) span(s, StyleSpan(Typeface.BOLD))
                    cell = cell.next
                }
            } else {
                rows(c)
            }
            c = c.next
        }
    }

    override fun visit(text: Text) {
        if (inLink) return add(text.literal)
        val linked = SpannableString(text.literal)
        Linkify.addLinks(linked, Linkify.WEB_URLS)
        // Linkify links rtsp and ftp addresses too.
        linked.getSpans(0, linked.length, URLSpan::class.java).filterNot { Markdown.opens(it.url) }.forEach(linked::removeSpan)
        add(linked)
    }

    override fun visit(code: Code) {
        val s = out.length
        add(code.literal)
        span(s, TypefaceSpan("monospace"), RelativeSizeSpan(0.875f), BackgroundColorSpan(codeFill))
    }

    override fun visit(e: Emphasis) {
        val s = out.length
        visitChildren(e)
        span(s, StyleSpan(Typeface.ITALIC))
    }

    override fun visit(e: StrongEmphasis) {
        val s = out.length
        visitChildren(e)
        span(s, StyleSpan(Typeface.BOLD))
    }

    override fun visit(node: CustomNode) {
        val s = out.length
        visitChildren(node)
        if (node is Strikethrough) span(s, StrikethroughSpan())
    }

    override fun visit(link: Link) = link(link, link.destination)

    // A picture shows its words, a link to it.
    override fun visit(image: Image) = link(image, image.destination)

    private fun link(node: Node, url: String) {
        val s = out.length
        val was = inLink
        inLink = true
        visitChildren(node)
        inLink = was
        if (out.length == s) add(url)
        if (Markdown.opens(url)) span(s, URLSpan(url))
    }

    override fun visit(html: HtmlInline) = add(html.literal)

    override fun visit(br: SoftLineBreak) = add(" ")

    override fun visit(br: HardLineBreak) = add("\n")
}

/** A list item's room, with its marker (• or 1.) at the end of it on the item's first line. */
private class Marker(private val marker: String, private val width: Int, private val color: Int) : LeadingMarginSpan {
    override fun getLeadingMargin(first: Boolean) = width

    override fun drawLeadingMargin(
        c: Canvas, p: Paint, x: Int, dir: Int, top: Int, baseline: Int, bottom: Int,
        text: CharSequence, start: Int, end: Int, first: Boolean, layout: Layout?,
    ) {
        if ((text as? Spanned)?.getSpanStart(this) != start) return
        val was = p.color
        p.color = color
        val w = p.measureText(marker)
        val gap = width / 4f
        val at = if (dir > 0) maxOf(x.toFloat(), x + width - gap - w) else x - width + gap
        c.drawText(marker, at, baseline.toFloat(), p)
        p.color = was
    }
}

/** A code block's band, from inset (the lists' and quotes' margin) to the right. */
private class Band(private val fill: Int, private val inset: Int) : LineBackgroundSpan {
    override fun drawBackground(
        c: Canvas, p: Paint, left: Int, right: Int, top: Int, baseline: Int, bottom: Int,
        text: CharSequence, start: Int, end: Int, lnum: Int,
    ) {
        val was = p.color
        p.color = fill
        c.drawRect((left + inset).toFloat(), top.toFloat(), right.toFloat(), bottom.toFloat(), p)
        p.color = was
    }
}

/** A thematic break: a hairline across its line. */
private class Rule(private val color: Int, private val height: Int, private val inset: Int) : LineBackgroundSpan {
    override fun drawBackground(
        c: Canvas, p: Paint, left: Int, right: Int, top: Int, baseline: Int, bottom: Int,
        text: CharSequence, start: Int, end: Int, lnum: Int,
    ) {
        val was = p.color
        p.color = color
        val y = (top + bottom - height) / 2f
        c.drawRect((left + inset).toFloat(), y, right.toFloat(), y + height, p)
        p.color = was
    }
}
