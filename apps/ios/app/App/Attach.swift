import PhotosUI
import SwiftUI

/// The paper clip of the message box: pictures from the photo library, up
/// to Picture.most (apps/desktop/ui/composermenus.go, attachButton).
struct AttachButton: View {
    @Binding var x: Attachments
    @Binding var problem: String?
    @State private var picking = false
    @State private var chosen: [PhotosPickerItem] = []

    var body: some View {
        Button { picking = true } label: { Image(systemName: "paperclip") }
        .buttonStyle(ToolStyle())
        .disabled(x.room == 0)
        .accessibilityLabel(Text("Pictures"))
        .photosPicker(isPresented: $picking, selection: $chosen, maxSelectionCount: max(1, x.room), matching: .images)
        .onChange(of: chosen) { _, items in load(items) }
        #if DEBUG
        .onAppear {
            if Demo.open == "photos" && !Demo.photosShown {
                Demo.photosShown = true
                picking = true
            }
        }
        #endif
    }

    private func load(_ items: [PhotosPickerItem]) {
        guard !items.isEmpty else { return }
        chosen = []
        let items = Array(items.prefix(x.room))
        x.loading += items.count
        problem = nil
        Task {
            for item in items {
                let pic = await Self.read(item)
                x.loading -= 1
                if let pic {
                    if x.pictures.count < Picture.most { x.pictures.append(pic) }
                } else {
                    problem = L.pictureUnreadable
                }
            }
        }
    }

    private static func read(_ item: PhotosPickerItem) async -> Picture? {
        guard let data = try? await item.loadTransferable(type: Data.self) else { return nil }
        return await Task.detached { Picture(data) }.value
    }
}

/// The pictures that go with the message in the box, as removable
/// thumbnails.
struct AttachmentChips: View {
    @Binding var x: Attachments

    var body: some View {
        if !x.isEmpty || x.loading > 0 {
            HStack(spacing: 6) { thumbs }
        }
    }

    @ViewBuilder private var thumbs: some View {
        ForEach(Array(x.pictures.enumerated()), id: \.element.id) { i, p in thumb(p, i + 1) }
        ForEach(0..<x.loading, id: \.self) { _ in
            RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Color.boxFill).frame(width: 44, height: 44)
                .overlay { ProgressView() }
        }
    }

    /// A picture's thumbnail, 44 points with a radius of 8, and its × on the
    /// corner (apps/desktop/ui/composermenus.go, thumbnail).
    private func thumb(_ p: Picture, _ n: Int) -> some View {
        Image(uiImage: p.thumb)
            .resizable()
            .scaledToFill()
            .frame(width: 44, height: 44)
            .clipShape(RoundedRectangle(cornerRadius: 8, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Color.boxLine, lineWidth: 1))
            .accessibilityLabel(Text("Picture \(n)"))
            .overlay(alignment: .topTrailing) {
                Button { x.pictures.removeAll { $0.id == p.id } } label: {
                    Image(systemName: "xmark")
                        .font(.system(size: 7, weight: .bold))
                        .foregroundStyle(Color.boxCard)
                        .frame(width: 16, height: 16)
                        .background(Circle().fill(Color.boxInk))
                        .overlay(Circle().strokeBorder(Color.boxCard, lineWidth: 1.5))
                        .contentShape(Rectangle().inset(by: -8))
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text("Remove \(String(localized: "Picture \(n)"))"))
                .offset(x: 5, y: -5)
            }
    }
}

/// What went with a message: how many pictures, and a question about the
/// screen (apps/desktop/ui/threadview.go, messageChips).
struct MessageTags: View {
    let images: Int?
    let screen: Bool?

    var body: some View {
        let n = images ?? 0
        if n > 0 || screen == true {
            HStack(spacing: 6) {
                if n > 0 { tag(Text(verbatim: L.pictures(n)), "photo") }
                if screen == true { tag(Text("About the screen"), "eye") }
            }
        }
    }

    private func tag(_ text: Text, _ icon: String) -> some View {
        HStack(spacing: 4) {
            Image(systemName: icon)
            text
        }
        .font(.caption)
        .foregroundStyle(Color.automanAccent)
        .padding(.horizontal, 6)
        .padding(.vertical, 2)
        .background(Color.automanAccent.opacity(0.13), in: RoundedRectangle(cornerRadius: 5))
    }
}
