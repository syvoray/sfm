// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import UIKit
import UniformTypeIdentifiers

/// SFM in the share sheet. Flutter does not run here (an extension has little memory): what was
/// shared is copied into the app group's inbox, iOS is asked to open the app at sfm://share, and
/// the request ends. The app drains the inbox whenever it becomes active, so nothing is lost if
/// it does not open.
final class ShareViewController: UIViewController {
  private let label = UILabel()
  private var started = false

  override func viewDidLoad() {
    super.viewDidLoad()
    // A swipe down would end the request in the middle of the copy.
    isModalInPresentation = true
    view.backgroundColor = .systemBackground
    label.text = NSLocalizedString("share.saving", comment: "While the shared items are copied")
    label.textAlignment = .center
    label.numberOfLines = 0
    label.font = .preferredFont(forTextStyle: .body)
    label.adjustsFontForContentSizeCategory = true
    label.translatesAutoresizingMaskIntoConstraints = false
    view.addSubview(label)
    let margins = view.layoutMarginsGuide
    NSLayoutConstraint.activate([
      label.centerYAnchor.constraint(equalTo: margins.centerYAnchor),
      label.leadingAnchor.constraint(equalTo: margins.leadingAnchor),
      label.trailingAnchor.constraint(equalTo: margins.trailingAnchor),
    ])
  }

  override func viewDidAppear(_ animated: Bool) {
    super.viewDidAppear(animated)
    // viewDidAppear runs again when the sheet comes back: the items are saved once.
    guard !started else { return }
    started = true
    Task { await save() }
  }

  private func save() async {
    guard let inbox = ShareInbox.shared(), let batch = try? inbox.newBatch() else {
      await fail()
      return
    }
    let attachments = (extensionContext?.inputItems ?? [])
      .compactMap { $0 as? NSExtensionItem }
      .flatMap { $0.attachments ?? [] }
    // One at a time: the batch numbers its files in the order they are added.
    for provider in attachments {
      await add(provider, to: batch)
    }
    guard !batch.isEmpty, (try? batch.commit()) != nil else {
      await fail()
      return
    }
    openApp()
    extensionContext?.completeRequest(returningItems: nil)
  }

  /// A file first, then a link or a text, as ShareInbox.source chooses. An item that cannot be
  /// read is left out.
  private func add(_ provider: NSItemProvider, to batch: ShareInbox.BatchWriter) async {
    let suggested = provider.suggestedName
    switch ShareInbox.source(types: provider.registeredTypeIdentifiers, suggestedName: suggested) {
    case .url:
      guard let url = await load(URL.self, from: provider) else { return }
      if url.isFileURL {
        Self.copy(url, named: suggested, to: batch)
      } else {
        batch.addText(url.absoluteString)
      }
    case .text:
      if let text = await load(String.self, from: provider) {
        batch.addText(text)
      }
    case .file(let type):
      await withCheckedContinuation { (done: CheckedContinuation<Void, Never>) in
        _ = provider.loadFileRepresentation(forTypeIdentifier: type) { file, _ in
          // The provider deletes its temporary file when this handler returns: copy it here.
          if let file {
            Self.copy(file, named: suggested, to: batch)
          }
          done.resume()
        }
      }
    case nil:
      return
    }
  }

  /// Copies a file into the batch under the provider's name. Another app's file URL may come with
  /// a security scope to open first.
  private nonisolated static func copy(
    _ file: URL, named suggested: String?, to batch: ShareInbox.BatchWriter
  ) {
    let scoped = file.startAccessingSecurityScopedResource()
    defer {
      if scoped {
        file.stopAccessingSecurityScopedResource()
      }
    }
    let mime = UTType(filenameExtension: file.pathExtension)?.preferredMIMEType
    try? batch.addFile(copying: file, name: name(suggested, file: file), mime: mime)
  }

  private func load<T: _ObjectiveCBridgeable>(_ type: T.Type, from provider: NSItemProvider) async
    -> T? where T._ObjectiveCType: NSItemProviderReading
  {
    await withCheckedContinuation { (done: CheckedContinuation<T?, Never>) in
      _ = provider.loadObject(ofClass: type) { value, _ in done.resume(returning: value) }
    }
  }

  /// The provider's suggested name, with the extension of its file when the name has none.
  private nonisolated static func name(_ suggested: String?, file: URL) -> String {
    guard let suggested, !suggested.isEmpty else {
      return file.lastPathComponent
    }
    if (suggested as NSString).pathExtension.isEmpty, !file.pathExtension.isEmpty {
      return "\(suggested).\(file.pathExtension)"
    }
    return suggested
  }

  /// Says that the items could not be kept, then ends the request.
  private func fail() async {
    label.text = NSLocalizedString("share.failed", comment: "When the shared items were not kept")
    try? await Task.sleep(nanoseconds: 2_000_000_000)
    extensionContext?.completeRequest(returningItems: nil)
  }

  /// An extension has no UIApplication.shared; the responder chain still reaches the app's.
  private func openApp() {
    let url = URL(string: "sfm://share")!
    var responder: UIResponder? = self
    while let current = responder {
      if let application = current as? UIApplication {
        application.open(url, options: [:], completionHandler: nil)
        return
      }
      responder = current.next
    }
  }
}
