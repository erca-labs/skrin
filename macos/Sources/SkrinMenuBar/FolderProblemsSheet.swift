import AppKit
import SwiftUI
import UniformTypeIdentifiers

/// Which files in a folder don't sync, why, and what to do about each.
struct FolderProblemsSheet: View {
    @ObservedObject var controller: AgentController
    /// The folder as it was when the sheet opened.
    let opened: AgentFolder
    @Environment(\.dismiss) private var dismiss

    /// The folder as it is now, so that what's solved goes away.
    private var folder: AgentFolder {
        controller.status?.folders?.first { $0.id == opened.id } ?? opened
    }

    private var problems: [FolderProblem] {
        folder.problems ?? []
    }

    private var isChecking: Bool {
        controller.isBusy || folder.state == "scanning" || folder.state == "syncing"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            VStack(alignment: .leading, spacing: 4) {
                Text(title)
                    .font(.headline)
                Text(explanation)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if let error = controller.errorMessage, !error.isEmpty {
                SkrinAlertBanner(message: error) {
                    controller.errorMessage = nil
                }
            }

            if problems.count > 3 {
                ScrollView {
                    rows
                }
                .frame(height: 300)
            } else if !problems.isEmpty {
                rows
            }

            HStack(spacing: 8) {
                Spacer()
                Button(folder.hasError ? "Close" : "Done") {
                    controller.errorMessage = nil
                    dismiss()
                }
                .keyboardShortcut(.cancelAction)

                if folder.hasError {
                    Button {
                        Task { _ = await controller.retryFolder(id: folder.id) }
                    } label: {
                        Text(isChecking ? "Checking…" : "Try Again")
                            .foregroundStyle(SkrinTheme.actionForeground)
                    }
                    .skrinProminentButton()
                    .tint(SkrinTheme.action)
                    .keyboardShortcut(.defaultAction)
                    .disabled(isChecking)
                }
            }
        }
        .padding(20)
        .frame(width: 460)
        .tint(SkrinTheme.primary)
    }

    private var title: String {
        guard folder.hasError else { return "Nothing in “\(folder.name)” needs attention now" }
        switch folder.syncErrors ?? 0 {
        case 0:
            return "“\(folder.name)” needs attention"
        case 1:
            return "1 file in “\(folder.name)” needs attention"
        case let count:
            return "\(count) files in “\(folder.name)” need attention"
        }
    }

    private var explanation: String {
        if !folder.hasError {
            return "You can close this."
        }
        if problems.isEmpty {
            return "Skrin couldn’t find out what’s wrong yet. Try again in a moment."
        }
        if folder.state == "error" {
            return "It doesn’t sync until this is solved."
        }
        return "Everything else in the folder keeps syncing."
    }

    private var rows: some View {
        VStack(alignment: .leading, spacing: 12) {
            ForEach(problems, id: \.path) { problem in
                row(problem)
                if problem != problems.last {
                    Divider()
                }
            }
            if more > 0 {
                Text(more == 1 ? "And 1 more file" : "And \(more) more files")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
        }
    }

    /// Only the first files come with a name.
    private var more: Int64 {
        (folder.syncErrors ?? 0) - Int64(problems.filter { !$0.path.isEmpty }.count)
    }

    private func row(_ problem: FolderProblem) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Image(nsImage: icon(problem))
                .resizable()
                .frame(width: 28, height: 28)
                .accessibilityHidden(true)

            VStack(alignment: .leading, spacing: 2) {
                Text(problem.path.isEmpty ? folder.name : (problem.path as NSString).lastPathComponent)
                    .lineLimit(1)
                    .truncationMode(.middle)
                if let place = place(problem) {
                    Text(place)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                Text(problem.message)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                    .padding(.top, 2)
            }
            .help(problem.detail)

            Spacer(minLength: 8)

            Button("Show in Finder") {
                controller.showInFinder(problem.path, in: folder)
            }
            .controlSize(.small)
            .fixedSize()
        }
    }

    /// The folder a file is in, unless it's right inside the synced one.
    private func place(_ problem: FolderProblem) -> String? {
        let parent = (problem.path as NSString).deletingLastPathComponent
        return parent.isEmpty ? nil : "In \(parent)"
    }

    private func icon(_ problem: FolderProblem) -> NSImage {
        if problem.path.isEmpty {
            return folder.icon
        }
        let path = (folder.path as NSString).appendingPathComponent(problem.path)
        if FileManager.default.fileExists(atPath: path) {
            return NSWorkspace.shared.icon(forFile: path)
        }
        return NSWorkspace.shared.icon(for: UTType(filenameExtension: (path as NSString).pathExtension) ?? .data)
    }
}
