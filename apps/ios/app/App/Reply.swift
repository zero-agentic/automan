import Markdown
import SwiftUI

/// The model's reply with its Markdown shown as it reads, as on the desktop
/// (apps/desktop/ui/threadview.go, replyItem): swift-markdown parses it, these views
/// draw the tree. HTML shows as text.
struct ReplyText: View {
    private let document: Markdown.Document

    init(_ source: String) {
        document = Markdown.Document(parsing: source, options: [.disableSmartOpts, .disableSourcePosOpts])
    }

    var body: some View {
        Blocks(parent: document, depth: 0)
    }
}

/// A container's blocks, one under the other; depth is how deep in lists.
private struct Blocks: View {
    let parent: any Markup
    let depth: Int
    var spacing: CGFloat = 8

    var body: some View {
        VStack(alignment: .leading, spacing: spacing) {
            ForEach(Array(parent.children.enumerated()), id: \.offset) { _, child in
                Block(markup: child, depth: depth)
            }
        }
    }
}

private struct Block: View {
    let markup: any Markup
    let depth: Int

    var body: some View {
        switch markup {
        case let p as Paragraph:
            SwiftUI.Text(Inlines.of(p))
        case let h as Heading:
            SwiftUI.Text(Inlines.of(h)).font(h.level == 1 ? .title3.bold() : h.level == 2 ? .headline : .subheadline.bold())
        case let c as CodeBlock:
            ScrollView(.horizontal, showsIndicators: false) {
                SwiftUI.Text(verbatim: c.code.trimmingTrailingNewlines).font(.callout.monospaced()).padding(10)
            }
            .background(Color.secondary.opacity(0.1), in: RoundedRectangle(cornerRadius: 8))
        case let q as BlockQuote:
            Blocks(parent: q, depth: depth)
                .foregroundStyle(.secondary)
                .padding(.leading, 12)
                .overlay(alignment: .leading) { Rectangle().fill(.quaternary).frame(width: 3) }
        case let l as OrderedList:
            ListBlock(list: l, start: Int(l.startIndex), depth: depth)
        case let l as UnorderedList:
            ListBlock(list: l, start: nil, depth: depth)
        case let t as Markdown.Table:
            TableBlock(table: t)
        case is ThematicBreak:
            Divider()
        case let h as HTMLBlock:
            SwiftUI.Text(verbatim: h.rawHTML.trimmingTrailingNewlines)
        default:
            SwiftUI.Text(verbatim: markup.format())
        }
    }
}

/// A list's items, each after its number, bullet or check box.
private struct ListBlock: View {
    let list: any ListItemContainer
    let start: Int?
    let depth: Int

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(Array(list.listItems.enumerated()), id: \.offset) { i, item in
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    marker(i, item.checkbox)
                    Blocks(parent: item, depth: depth + 1, spacing: 4).fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }

    @ViewBuilder private func marker(_ i: Int, _ box: Checkbox?) -> some View {
        if let box {
            SwiftUI.Image(systemName: box == .checked ? "checkmark.square" : "square").foregroundStyle(.secondary)
        } else if let start {
            SwiftUI.Text(verbatim: "\(start + i).").monospacedDigit()
        } else {
            SwiftUI.Text(verbatim: ["•", "◦", "▪"][min(depth, 2)])
        }
    }
}

private struct TableBlock: View {
    let table: Markdown.Table

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 6) {
                row(table.head, head: true)
                Divider()
                ForEach(Array(table.body.rows.enumerated()), id: \.offset) { _, r in row(r, head: false) }
            }
            .font(.callout)
        }
    }

    private func row(_ r: some TableCellContainer, head: Bool) -> some View {
        GridRow {
            ForEach(Array(r.cells.enumerated()), id: \.offset) { _, c in
                SwiftUI.Text(Inlines.of(c)).fontWeight(head ? .semibold : nil)
            }
        }
    }
}

/// A block's inline content as one string: emphasis, strikethrough and
/// code as presentation intents, links to the web and mail tappable (Text
/// opens them through openURL).
private enum Inlines {
    static func of(_ m: any Markup) -> AttributedString {
        var out = AttributedString()
        append(m, to: &out, intent: [], link: nil)
        return out
    }

    private static func append(_ m: any Markup, to out: inout AttributedString, intent: InlinePresentationIntent, link: URL?) {
        for child in m.children {
            switch child {
            case let t as Markdown.Text:
                out += run(t.string, intent, link)
            case is SoftBreak:
                out += run(" ", intent, link)
            case is LineBreak:
                out += run("\n", intent, link)
            case let c as InlineCode:
                var r = run(c.code, intent.union(.code), link)
                r.backgroundColor = Color.secondary.opacity(0.15)
                out += r
            case is Strong:
                append(child, to: &out, intent: intent.union(.stronglyEmphasized), link: link)
            case is Emphasis:
                append(child, to: &out, intent: intent.union(.emphasized), link: link)
            case is Strikethrough:
                append(child, to: &out, intent: intent.union(.strikethrough), link: link)
            case let l as Markdown.Link:
                append(child, to: &out, intent: intent, link: opens(l.destination) ?? link)
            case let h as InlineHTML:
                out += run(h.rawHTML, intent, link)
            default:
                if child.childCount > 0 {
                    append(child, to: &out, intent: intent, link: link)
                } else if let p = child as? PlainTextConvertibleMarkup {
                    out += run(p.plainText, intent, link)
                }
            }
        }
    }

    /// A link's address when it may open: the web and mail only, as on the
    /// desktop and Android, nothing that starts another app.
    private static func opens(_ destination: String?) -> URL? {
        guard let url = destination.flatMap(URL.init(string:)),
              ["http", "https", "mailto"].contains(url.scheme?.lowercased() ?? "") else { return nil }
        return url
    }

    private static func run(_ s: String, _ intent: InlinePresentationIntent, _ link: URL?) -> AttributedString {
        var r = AttributedString(s)
        if !intent.isEmpty { r.inlinePresentationIntent = intent }
        r.link = link
        return r
    }
}

private extension String {
    var trimmingTrailingNewlines: String {
        var s = Substring(self)
        while s.last?.isNewline == true { s = s.dropLast() }
        return String(s)
    }
}
