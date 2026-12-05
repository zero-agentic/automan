import PhotosUI
import SwiftUI

/// The paper clip of a message field: pictures from the photo library, up
/// to Picture.most, and the current screen (ui/composermenus.go,
/// attachButton).
struct AttachButton: View {
    @Binding var x: Attachments
    @Binding var problem: String?
    @State private var picking = false
    @State private var chosen: [PhotosPickerItem] = []

    var body: some View {
        Menu {
            Button { picking = true } label: {
                Label("Pictures", systemImage: "photo.on.rectangle")
                Text("Up to \(Picture.most)")
            }
            .disabled(x.room == 0)
            Toggle(isOn: $x.screen) { Label("Current screen", systemImage: "iphone") }
        } label: {
            Image(systemName: "paperclip").font(.title3)
        }
        .menuOrder(.fixed)
        .buttonStyle(.borderless)
        .accessibilityLabel(Text("Attach"))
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

/// What goes with the message in a field, each removable: the pictures as
/// thumbnails, the screen as a chip.
struct AttachmentChips: View {
    @Binding var x: Attachments

    var body: some View {
        if !x.isEmpty || x.loading > 0 {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 10) {
                    thumbs
                    if x.screen { screenChip }
                }
                VStack(alignment: .leading, spacing: 10) {
                    HStack(spacing: 10) { thumbs }
                    if x.screen { screenChip }
                }
            }
            .padding(.vertical, 6)
        }
    }

    @ViewBuilder private var thumbs: some View {
        ForEach(Array(x.pictures.enumerated()), id: \.element.id) { i, p in thumb(p, i + 1) }
        ForEach(0..<x.loading, id: \.self) { _ in
            RoundedRectangle(cornerRadius: 10).fill(.quaternary).frame(width: 56, height: 56)
                .overlay { ProgressView() }
        }
    }

    private func thumb(_ p: Picture, _ n: Int) -> some View {
        Image(uiImage: p.thumb)
            .resizable()
            .scaledToFill()
            .frame(width: 56, height: 56)
            .clipShape(RoundedRectangle(cornerRadius: 10))
            .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(.separator, lineWidth: 0.5))
            .accessibilityLabel(Text("Picture \(n)"))
            .overlay(alignment: .topTrailing) {
                remove { x.pictures.removeAll { $0.id == p.id } }
                    .accessibilityLabel(Text("Remove \(String(localized: "Picture \(n)"))"))
                    .offset(x: 6, y: -6)
            }
    }

    private var screenChip: some View {
        HStack(spacing: 6) {
            Image(systemName: "iphone").foregroundStyle(.secondary)
            Text("Current screen").lineLimit(1).fixedSize()
            remove { x.screen = false }
                .accessibilityLabel(Text("Remove \(String(localized: "Current screen"))"))
        }
        .font(.footnote)
        .padding(.leading, 10)
        .padding(.trailing, 6)
        .frame(height: 32)
        .background(.quaternary.opacity(0.6), in: Capsule())
    }

    private func remove(_ action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: "xmark.circle.fill")
                .symbolRenderingMode(.palette)
                .foregroundStyle(.white, Color.black.opacity(0.55))
                .font(.system(size: 18))
        }
        .buttonStyle(.borderless)
    }
}

/// What went with a message: how many pictures, and a question about the
/// screen (ui/threadview.go, messageChips).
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
