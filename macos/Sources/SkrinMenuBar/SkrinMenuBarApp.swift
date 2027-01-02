import AppKit
import SwiftUI

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        _ = AppUpdater.shared
        NSAppleEventManager.shared().setEventHandler(
            self,
            andSelector: #selector(handleURLEvent(_:withReplyEvent:)),
            forEventClass: AEEventClass(kInternetEventClass),
            andEventID: AEEventID(kAEGetURL)
        )
    }

    @objc private func handleURLEvent(_ event: NSAppleEventDescriptor, withReplyEvent _: NSAppleEventDescriptor) {
        guard let value = event.paramDescriptor(forKeyword: AEKeyword(keyDirectObject))?.stringValue,
              let url = URL(string: value)
        else { return }
        Task { @MainActor in
            AgentController.shared.handleDeepLink(url)
        }
    }

    func applicationWillTerminate(_ notification: Notification) {
        AgentController.shared.stopAgent()
    }
}

@main
struct SkrinMenuBarApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @StateObject private var controller = AgentController.shared

    var body: some Scene {
        MenuBarExtra {
            PopoverContent(controller: controller)
        } label: {
            Image(nsImage: SkrinMenuBarIcon.image(for: controller.overallSyncState))
                .accessibilityLabel("Skrin — \(controller.stateLabel)")
        }
        .menuBarExtraStyle(.window)

        Window("Folders", id: "volumes") {
            ManageVolumesView(controller: controller)
        }
        .defaultSize(width: 520, height: 420)
    }
}

/// The menu behind the menu bar icon. It uses standard controls and paints no background of its own,
/// so macOS draws the panel: Liquid Glass on macOS 26 and later, the usual menu material before that.
private struct PopoverContent: View {
    @ObservedObject var controller: AgentController
    @Environment(\.openWindow) private var openWindow

    private var isPairing: Bool {
        controller.showPairing || !controller.isPaired
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header

            if let error = controller.activeErrorMessage {
                SkrinAlertBanner(message: error) {
                    controller.dismissError()
                }
                .padding(.top, 12)
            }

            Divider()
                .padding(.vertical, 10)

            if isPairing {
                pairingForm
            } else if let status = controller.status {
                folderSection(status)
            } else {
                startingRow
            }

            Divider()
                .padding(.top, 10)
                .padding(.bottom, 8)

            footer
        }
        .padding(14)
        .frame(width: 300)
        .tint(SkrinTheme.primary)
    }

    // MARK: Header

    private var header: some View {
        HStack(spacing: 10) {
            HStack(spacing: 10) {
                SkrinMark()
                    .frame(width: 32, height: 32)

                VStack(alignment: .leading, spacing: 1) {
                    Text("Skrin")
                        .font(.headline)
                    HStack(spacing: 6) {
                        if showsStatusDot {
                            SkrinStatusDot(state: controller.overallSyncState)
                        }
                        Text(controller.summaryLabel)
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                            .monospacedDigit()
                            .lineLimit(1)
                    }
                }

                Spacer(minLength: 0)
            }
            .contentShape(Rectangle())
            .help(deviceDetail)

            if !isPairing, let status = controller.status {
                Toggle(
                    "Sync",
                    isOn: Binding(
                        get: { !(controller.pendingPause ?? status.paused) },
                        set: { _ in Task { await controller.togglePause() } }
                    )
                )
                .toggleStyle(.switch)
                .controlSize(.small)
                .labelsHidden()
                .disabled(controller.isBusy)
                .help(status.paused ? "Resume sync on this Mac" : "Pause sync on this Mac")
            }
        }
    }

    /// The words are enough for the states that aren't about health.
    private var showsStatusDot: Bool {
        switch controller.overallSyncState {
        case .synced, .error, .offline:
            return true
        default:
            return false
        }
    }

    private var deviceDetail: String {
        guard let status = controller.status else { return "" }
        var parts = [status.deviceName, status.serverHost]
        if let relative = status.relativeLastSynced {
            parts.append("Last synced: \(relative)")
        }
        return parts.filter { !$0.isEmpty }.joined(separator: "\n")
    }

    // MARK: Folders

    private func folderSection(_ status: AgentStatus) -> some View {
        let all = status.folders ?? []
        let synced = all.filter { $0.isSynced }
        let others = all.count - synced.count

        return VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text("Folders")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(.secondary)
                Spacer()
                Button("Manage…") {
                    openFoldersWindow()
                }
                .buttonStyle(.plain)
                .font(.subheadline.weight(.medium))
                .foregroundStyle(SkrinTheme.primary)
            }

            if synced.isEmpty {
                Text("No folders are synced on this Mac yet.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .padding(.vertical, 8)
            } else if synced.count > 7 {
                ScrollView {
                    folderRows(synced)
                }
                .frame(height: 260)
            } else {
                folderRows(synced)
            }

            if others > 0 {
                Text(others == 1 ? "1 more folder can be synced" : "\(others) more folders can be synced")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .padding(.top, 2)
            }
        }
    }

    private func folderRows(_ folders: [AgentFolder]) -> some View {
        VStack(spacing: 0) {
            ForEach(folders) { folder in
                PopoverFolderRow(
                    folder: folder,
                    controller: controller,
                    onManage: openFoldersWindow,
                    onShowProblems: {
                        controller.problemsFolder = folder
                        openFoldersWindow()
                    }
                )
            }
        }
        // The highlight reaches outside the text, which stays in line with everything else.
        .padding(.horizontal, -6)
    }

    private var startingRow: some View {
        HStack(spacing: 10) {
            ProgressView()
                .controlSize(.small)
            Text("Starting sync on this Mac")
            Spacer()
            Button("Retry") {
                Task { await controller.bootstrap() }
            }
        }
    }

    // MARK: Pairing

    private var pairingForm: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Open Devices in Skrin, choose Pair a Mac, and paste the code here.")
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            VStack(alignment: .leading, spacing: 4) {
                Text("Server address")
                    .font(.subheadline.weight(.medium))
                TextField("https://skrin.example.com", text: $controller.pairServer)
                    .textFieldStyle(.roundedBorder)
                    .disableAutocorrection(true)
                    .onSubmit {
                        Task { await controller.pair() }
                    }
            }

            VStack(alignment: .leading, spacing: 4) {
                Text("Pairing code")
                    .font(.subheadline.weight(.medium))
                TextField("XXXX-XXXX", text: $controller.pairCode)
                    .textFieldStyle(.roundedBorder)
                    .font(.body.monospaced())
                    .disableAutocorrection(true)
                    .onSubmit {
                        Task { await controller.pair() }
                    }
            }

            HStack(spacing: 8) {
                Spacer()
                if controller.isPaired {
                    Button("Cancel") {
                        controller.showPairing = false
                    }
                }
                Button {
                    Task { await controller.pair() }
                } label: {
                    Text(controller.isBusy ? "Connecting…" : "Connect Mac")
                        .foregroundStyle(SkrinTheme.actionForeground)
                }
                .skrinProminentButton()
                .tint(SkrinTheme.action)
                .disabled(controller.isBusy || isBlank(controller.pairServer) || isBlank(controller.pairCode))
            }
            .padding(.top, 2)
        }
    }

    private func isBlank(_ text: String) -> Bool {
        text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    // MARK: Footer

    private var footer: some View {
        HStack(spacing: 8) {
            Button {
                controller.openInBrowser()
            } label: {
                HStack(spacing: 9) {
                    Image(systemName: "globe")
                        .font(.system(size: 15))
                        .foregroundStyle(.secondary)
                        .frame(width: PopoverRowStyle.iconSize)
                    Text("Open in Browser")
                    Spacer(minLength: 0)
                }
            }
            .buttonStyle(PopoverRowStyle())
            .padding(.leading, -6)
            .disabled(controller.status == nil && isBlank(controller.pairServer))

            moreMenu
        }
        .padding(.bottom, -4)
    }

    private var moreMenu: some View {
        Menu {
            Toggle(
                "Open at Login",
                isOn: Binding(
                    get: { controller.launchAtLogin },
                    set: { controller.setLaunchAtLogin($0) }
                )
            )

            Divider()

            if !isPairing {
                Button("Pair Again…") {
                    controller.showPairing = true
                }
            }
            if AppUpdater.shared.isEnabled {
                Button("Check for Updates…") {
                    AppUpdater.shared.checkForUpdates()
                }
                Text("Version \(AppUpdater.shared.version)")
            }

            Divider()

            Button("Quit Skrin") {
                NSApplication.shared.terminate(nil)
            }
            .keyboardShortcut("q")
        } label: {
            Image(systemName: "ellipsis")
                .accessibilityLabel("More")
        }
        .menuStyle(.button)
        .menuIndicator(.hidden)
        .skrinRoundButton()
        .fixedSize()
        .help("More")
    }

    private func openFoldersWindow() {
        NSApp.activate(ignoringOtherApps: true)
        openWindow(id: "volumes")
    }
}

/// A row that lights up under the pointer, like the ones in the Mac's own menus.
private struct PopoverRowStyle: ButtonStyle {
    static let iconSize: CGFloat = 26

    func makeBody(configuration: Configuration) -> some View {
        Row(configuration: configuration)
    }

    private struct Row: View {
        let configuration: ButtonStyle.Configuration

        @Environment(\.isEnabled) private var isEnabled
        @State private var isHovering = false

        var body: some View {
            configuration.label
                .padding(.horizontal, 6)
                .padding(.vertical, 4)
                .frame(minHeight: 34)
                .background(
                    Color.primary.opacity(isEnabled && isHovering ? (configuration.isPressed ? 0.14 : 0.08) : 0),
                    in: RoundedRectangle(cornerRadius: 9, style: .continuous)
                )
                .opacity(isEnabled ? 1 : 0.45)
                .contentShape(Rectangle())
                .onHover { isHovering = $0 }
        }
    }
}

private struct PopoverFolderRow: View {
    let folder: AgentFolder
    @ObservedObject var controller: AgentController
    let onManage: () -> Void
    let onShowProblems: () -> Void

    @State private var isHovering = false

    var body: some View {
        Button {
            if folder.hasError {
                onShowProblems()
            } else {
                controller.openFolder(folder.path)
            }
        } label: {
            HStack(spacing: 9) {
                Image(nsImage: folder.icon)
                    .resizable()
                    .frame(width: PopoverRowStyle.iconSize, height: PopoverRowStyle.iconSize)
                    .accessibilityHidden(true)

                VStack(alignment: .leading, spacing: 0) {
                    Text(folder.name)
                        .lineLimit(1)
                    if let activity = folder.activityLabel {
                        Text(activity)
                            .font(.subheadline)
                            .foregroundStyle(folder.hasError ? AnyShapeStyle(SkrinTheme.downText) : AnyShapeStyle(.secondary))
                            .monospacedDigit()
                            .lineLimit(1)
                    }
                }

                Spacer(minLength: 4)

                if isHovering {
                    Text(folder.hasError ? "See What’s Wrong" : "Show in Finder")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .fixedSize()
                } else {
                    SkrinFolderAccessory(folder: folder)
                }
            }
        }
        .buttonStyle(PopoverRowStyle())
        .onHover { isHovering = $0 }
        .help(folder.shortPath)
        .contextMenu {
            if folder.hasError {
                Button("See What’s Wrong…") {
                    onShowProblems()
                }
                Divider()
            }
            Button("Show in Finder") {
                controller.openFolder(folder.path)
            }
            Button("Open in Browser") {
                controller.openFolderInBrowser(folder)
            }
            Divider()
            Button("Manage Folders…") {
                onManage()
            }
        }
    }
}

extension View {
    /// The one filled button, in the tint colour.
    @ViewBuilder
    func skrinProminentButton() -> some View {
        #if compiler(>=6.2)
        if #available(macOS 26.0, *) {
            buttonStyle(.glassProminent)
        } else {
            buttonStyle(.borderedProminent)
        }
        #else
        buttonStyle(.borderedProminent)
        #endif
    }

    /// A small round button for an icon. Older versions of macOS give it their normal shape.
    @ViewBuilder
    func skrinRoundButton() -> some View {
        #if compiler(>=6.2)
        if #available(macOS 26.0, *) {
            buttonStyle(.glass).buttonBorderShape(.circle).controlSize(.large)
        } else {
            buttonStyle(.bordered)
        }
        #else
        buttonStyle(.bordered)
        #endif
    }
}
