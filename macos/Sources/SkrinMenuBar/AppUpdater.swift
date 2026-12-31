import AppKit
import Sparkle

/// Keeps the app up to date. Updates download and install on their own; Skrin restarts to use
/// them once none of its windows are open.
@MainActor
final class AppUpdater: NSObject, SPUUpdaterDelegate, SPUStandardUserDriverDelegate {
    static let shared = AppUpdater()

    private var controller: SPUStandardUpdaterController?

    override private init() {
        super.init()
        // Only released builds know where to look. A build made on your own Mac stays as it is.
        guard Bundle.main.object(forInfoDictionaryKey: "SUFeedURL") != nil else { return }
        controller = SPUStandardUpdaterController(
            startingUpdater: true,
            updaterDelegate: self,
            userDriverDelegate: self
        )
    }

    var isEnabled: Bool { controller != nil }

    var version: String {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""
    }

    func checkForUpdates() {
        NSApp.activate(ignoringOtherApps: true)
        controller?.checkForUpdates(nil)
    }

    func updater(
        _: SPUUpdater,
        willInstallUpdateOnQuit _: SUAppcastItem,
        immediateInstallationBlock install: @escaping () -> Void
    ) -> Bool {
        Task { @MainActor in
            while Self.isInUse {
                try? await Task.sleep(nanoseconds: 60_000_000_000)
            }
            install()
        }
        return true
    }

    nonisolated var supportsGentleScheduledUpdateReminders: Bool { true }

    private static var isInUse: Bool {
        NSApp.keyWindow != nil
            || NSApp.windows.contains { $0.isVisible && $0.styleMask.contains(.titled) }
    }
}
