import AppKit
import Foundation
import ServiceManagement
import UniformTypeIdentifiers

struct AgentFolder: Codable, Identifiable, Equatable {
    let id: Int64
    let name: String
    let kind: String
    let role: String
    let folderID: String
    let path: String
    let canDelete: Bool?
    let state: String?
    let progress: Int?
    let needBytes: Int64?
    let needFiles: Int64?
    let syncErrors: Int64?
    let problems: [FolderProblem]?

    var isSynced: Bool {
        !path.isEmpty
    }

    var isShared: Bool {
        kind == "shared"
    }

    var isActivelySyncing: Bool {
        state == "scanning" || state == "syncing"
    }

    var hasError: Bool {
        state == "error" || (syncErrors ?? 0) > 0
    }

    var isPaused: Bool {
        state == "paused"
    }

    var shortPath: String {
        SkrinFormat.shortPath(path)
    }

    var syncState: SkrinSyncState {
        guard isSynced else { return .offline }
        if hasError { return .error }
        switch state {
        case "paused":
            return .paused
        case "scanning":
            return .scanning
        case "syncing":
            return .syncing
        case "idle":
            return .synced
        default:
            return .synced
        }
    }

    var syncLabel: String {
        guard isSynced else { return "Not synced" }
        if let errors = syncErrors, errors > 0 {
            return errors == 1 ? "1 file needs attention" : "\(errors) files need attention"
        }
        switch state {
        case "paused":
            return "Paused"
        case "scanning":
            return "Checking…"
        case "syncing":
            let pct = max(0, min(100, progress ?? 0))
            return "Syncing \(pct)%"
        case "error":
            return "Needs attention"
        case "idle":
            return "Synced"
        default:
            return role.capitalized
        }
    }

    var syncDetailLabel: String? {
        guard state == "syncing" else { return nil }
        var parts: [String] = []
        if let files = needFiles, files > 0 {
            parts.append(files == 1 ? "1 file" : "\(files) files")
        }
        if let bytes = needBytes, bytes > 0 {
            parts.append(SkrinFormat.bytes(bytes))
        }
        return parts.isEmpty ? nil : "\(parts.joined(separator: " · ")) left"
    }

    /// What the folder is busy with or what's wrong with it. Nil while it's fine.
    var activityLabel: String? {
        guard isSynced else { return nil }
        if hasError {
            return syncLabel
        }
        return isActivelySyncing ? syncDetailLabel ?? syncLabel : nil
    }

    /// The folder's own icon, as Finder shows it.
    var icon: NSImage {
        isSynced && FileManager.default.fileExists(atPath: path)
            ? NSWorkspace.shared.icon(forFile: path)
            : NSWorkspace.shared.icon(for: .folder)
    }

    enum CodingKeys: String, CodingKey {
        case id, name, kind, role, path, state, progress, problems
        case folderID = "folder_id"
        case canDelete = "can_delete"
        case needBytes = "need_bytes"
        case needFiles = "need_files"
        case syncErrors = "sync_errors"
    }
}

/// Something in a folder that doesn't sync, and what to do about it. The path is within the folder,
/// and empty if the folder itself is the problem.
struct FolderProblem: Codable, Equatable {
    let path: String
    let message: String
    let detail: String
}

struct FolderInspection: Codable, Equatable {
    let path: String
    let exists: Bool
    let nonEmpty: Bool
    let itemCount: Int

    enum CodingKeys: String, CodingKey {
        case path, exists
        case nonEmpty = "non_empty"
        case itemCount = "item_count"
    }
}

struct AgentStatus: Codable, Equatable {
    let serverURL: String
    let deviceName: String
    let syncDir: String
    let connected: Bool
    let paused: Bool
    let lastSyncedAt: String
    let folders: [AgentFolder]?
    let lastError: String

    var serverHost: String {
        SkrinFormat.serverHost(from: serverURL)
    }

    var relativeLastSynced: String? {
        SkrinFormat.relativeTime(from: lastSyncedAt)
    }

    var hasAnyError: Bool {
        if !lastError.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return true
        }
        return (folders ?? []).contains(where: { $0.isSynced && $0.hasError })
    }

    var activeSyncProgress: Int? {
        let syncing = (folders ?? []).filter { $0.isSynced && $0.state == "syncing" }
        guard !syncing.isEmpty else { return nil }
        let sum = syncing.reduce(0) { $0 + max(0, min(100, $1.progress ?? 0)) }
        return sum / syncing.count
    }

    var overallSyncState: SkrinSyncState {
        if paused {
            return .paused
        }
        if hasAnyError {
            return .error
        }
        if let folders {
            if folders.contains(where: { $0.isSynced && $0.state == "syncing" }) {
                return .syncing
            }
            if folders.contains(where: { $0.isSynced && $0.state == "scanning" }) {
                return .scanning
            }
        }
        return connected ? .synced : .offline
    }

    enum CodingKeys: String, CodingKey {
        case connected, paused, folders
        case serverURL = "server_url"
        case deviceName = "device_name"
        case syncDir = "sync_dir"
        case lastSyncedAt = "last_synced_at"
        case lastError = "last_error"
    }
}

@MainActor
final class AgentController: ObservableObject {
    static let shared = AgentController()

    @Published var status: AgentStatus?
    @Published var isPaired: Bool = false
    @Published var isBusy: Bool = false
    /// What pause is being changed to, so the switch doesn't flick back while the agent answers.
    @Published var pendingPause: Bool?
    @Published var errorMessage: String?
    @Published var dismissedAgentError: String?
    @Published var showPairing: Bool = false
    /// The folder whose problems the Folders window shows.
    @Published var problemsFolder: AgentFolder?
    @Published var pairServer: String = ""
    @Published var pairCode: String = ""
    @Published var launchAtLogin: Bool = false

    private let apiBase = URL(string: "http://127.0.0.1:47190")!
    private var agentProcess: Process?
    /// The agent stays stopped while this Mac is being paired.
    private var isPairingNow = false
    private var eventTask: Task<Void, Never>?
    private lazy var eventSession: URLSession = {
        let cfg = URLSessionConfiguration.default
        cfg.timeoutIntervalForRequest = 120
        cfg.timeoutIntervalForResource = 0
        return URLSession(configuration: cfg)
    }()

    init() {
        isPaired = FileManager.default.fileExists(atPath: Self.configURL.path)
        showPairing = !isPaired
        launchAtLogin = (SMAppService.mainApp.status == .enabled)
        startEventStream()
        Task {
            await bootstrap()
        }
    }

    static var configURL: URL {
        let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        return base.appendingPathComponent("skrin/agent.json")
    }

    var activeErrorMessage: String? {
        if let local = errorMessage, !local.isEmpty {
            return local
        }
        if let agentError = status?.lastError.trimmingCharacters(in: .whitespacesAndNewlines),
           !agentError.isEmpty,
           agentError != dismissedAgentError
        {
            return agentError
        }
        return nil
    }

    func dismissError() {
        if errorMessage != nil {
            errorMessage = nil
        } else if let agentError = status?.lastError.trimmingCharacters(in: .whitespacesAndNewlines), !agentError.isEmpty {
            dismissedAgentError = agentError
        }
    }

    var overallSyncState: SkrinSyncState {
        if !isPaired {
            return .unpaired
        }
        guard let status else {
            return .starting
        }
        return status.overallSyncState
    }

    var menuBarSymbol: String {
        switch overallSyncState {
        case .paused:
            return "pause.circle"
        case .synced, .syncing, .scanning:
            return "shippingbox.fill"
        default:
            return "shippingbox"
        }
    }

    var stateLabel: String {
        switch overallSyncState {
        case .unpaired:
            return "Not paired"
        case .starting:
            return "Starting…"
        case .paused:
            return "Paused"
        case .error:
            return "Needs attention"
        case .syncing:
            if let pct = status?.activeSyncProgress {
                return "Syncing \(pct)%"
            }
            return "Syncing…"
        case .scanning:
            return "Checking…"
        case .synced:
            return "Synced"
        case .offline:
            return "Offline"
        }
    }

    /// The state in a few more words, for the top of the menu and the Folders window.
    var summaryLabel: String {
        let synced = (status?.folders ?? []).filter { $0.isSynced }
        switch overallSyncState {
        case .synced:
            return synced.isEmpty ? "Connected" : "Everything is synced"
        case .error:
            let files = synced.reduce(0) { $0 + ($1.syncErrors ?? 0) }
            if files == 0 {
                return stateLabel
            }
            return files == 1 ? "1 file needs attention" : "\(files) files need attention"
        default:
            return stateLabel
        }
    }

    func agentBinaryURL() -> URL? {
        if let bundled = Bundle.main.executableURL?
            .deletingLastPathComponent()
            .appendingPathComponent("skrin-agent"),
            FileManager.default.isExecutableFile(atPath: bundled.path)
        {
            return bundled
        }

        let home = FileManager.default.homeDirectoryForCurrentUser
        let candidates = [
            home.appendingPathComponent(".local/bin/skrin-agent"),
            URL(fileURLWithPath: "/usr/local/bin/skrin-agent"),
            URL(fileURLWithPath: "/opt/homebrew/bin/skrin-agent"),
        ]
        return candidates.first { FileManager.default.isExecutableFile(atPath: $0.path) }
    }

    func bootstrap() async {
        await refreshStatus()
        if isPaired && status == nil {
            startAgentIfNeeded()
            try? await Task.sleep(nanoseconds: 800_000_000)
            await refreshStatus()
        }
    }

    func startEventStream() {
        eventTask?.cancel()
        eventTask = Task { [weak self] in
            while !Task.isCancelled {
                guard let self else { return }
                await self.consumeEventsOnce()
                try? await Task.sleep(nanoseconds: 2_000_000_000)
            }
        }
    }

    /// Shown while the agent has no password yet, or has just made a new one. The "Could not reach"
    /// start makes the next good answer clear it.
    private static let notReady = NSError(domain: "SkrinAgent", code: 2, userInfo: [
        NSLocalizedDescriptionKey: "Could not reach sync on this Mac yet. Try again in a moment.",
    ])

    /// The agent makes a new password every time it starts, so it's read for each request.
    private func agentRequest(_ url: URL) throws -> URLRequest {
        var request = URLRequest(url: url)
        request.setValue("1", forHTTPHeaderField: "X-Skrin-Request")
        let file = Self.configURL.deletingLastPathComponent()
            .appendingPathComponent("popover-127.0.0.1:47190.password")
        guard let password = try? String(contentsOf: file, encoding: .utf8) else {
            throw Self.notReady
        }
        let credentials = Data("skrin:\(password)".utf8).base64EncodedString()
        request.setValue("Basic \(credentials)", forHTTPHeaderField: "Authorization")
        return request
    }

    private func consumeEventsOnce() async {
        isPaired = FileManager.default.fileExists(atPath: Self.configURL.path)
        do {
            var request = try agentRequest(apiBase.appendingPathComponent("api/events"))
            request.setValue("text/event-stream", forHTTPHeaderField: "Accept")
            let (bytes, response) = try await eventSession.bytes(for: request)
            guard let http = response as? HTTPURLResponse, http.statusCode == 200 else {
                status = nil
                return
            }
            for try await line in bytes.lines {
                if Task.isCancelled { break }
                guard line.hasPrefix("data: ") else { continue }
                let jsonString = String(line.dropFirst(6))
                guard let data = jsonString.data(using: .utf8) else { continue }
                if let decoded = try? JSONDecoder().decode(AgentStatus.self, from: data) {
                    status = decoded
                    isPaired = FileManager.default.fileExists(atPath: Self.configURL.path)
                    if errorMessage?.hasPrefix("Could not reach") == true {
                        errorMessage = nil
                    }
                }
            }
        } catch {
            if !Task.isCancelled {
                status = nil
            }
        }
    }

    func refreshStatus() async {
        isPaired = FileManager.default.fileExists(atPath: Self.configURL.path)
        let url = apiBase.appendingPathComponent("api/status")
        do {
            var request = try agentRequest(url)
            request.timeoutInterval = 3
            let (data, response) = try await URLSession.shared.data(for: request)
            guard let http = response as? HTTPURLResponse, http.statusCode == 200 else {
                status = nil
                return
            }
            status = try JSONDecoder().decode(AgentStatus.self, from: data)
            if errorMessage?.hasPrefix("Could not reach") == true {
                errorMessage = nil
            }
        } catch {
            status = nil
        }
    }

    func togglePause() async {
        guard let current = status else { return }
        isBusy = true
        pendingPause = !current.paused
        errorMessage = nil
        defer {
            isBusy = false
            pendingPause = nil
        }

        let url = apiBase.appendingPathComponent("api/pause")
        do {
            var request = try agentRequest(url)
            request.httpMethod = "POST"
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = try? JSONEncoder().encode(["paused": !current.paused])
            let (data, response) = try await URLSession.shared.data(for: request)
            guard let http = response as? HTTPURLResponse, http.statusCode == 200 else {
                let isStale = (response as? HTTPURLResponse)?.statusCode == 401
                errorMessage = isStale ? Self.notReady.localizedDescription : "Could not change sync state."
                return
            }
            status = try JSONDecoder().decode(AgentStatus.self, from: data)
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    func pair() async {
        guard !isPairingNow else { return }
        let server = pairServer.trimmingCharacters(in: .whitespacesAndNewlines)
        let code = pairCode.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !server.isEmpty, !code.isEmpty else {
            errorMessage = "Enter both server URL and pairing code."
            return
        }
        guard let binary = agentBinaryURL() else {
            errorMessage = "skrin-agent was not found. Rebuild Skrin.app or run the installer."
            return
        }

        isPairingNow = true
        isBusy = true
        errorMessage = nil
        defer {
            isPairingNow = false
            isBusy = false
        }

        // A running agent keeps its old token, and can save its old configuration over the new one.
        guard await stopAgentForPairing() else {
            errorMessage = "Could not stop sync on this Mac. Try again in a moment."
            return
        }

        let hostName = Host.current().localizedName ?? "Mac"
        do {
            try await runProcess(binary: binary, args: [
                "pair",
                "--server", server,
                "--code", code,
                "--name", hostName,
            ])
            pairCode = ""
            isPaired = true
            showPairing = false
        } catch {
            errorMessage = error.localizedDescription
        }

        // Also after a failed pairing: a Mac that was paired before goes on syncing as it did.
        startAgent()
        try? await Task.sleep(nanoseconds: 1_000_000_000)
        await refreshStatus()
    }

    func handleDeepLink(_ url: URL) {
        guard url.scheme == "skrin", url.host == "pair" else { return }
        let components = URLComponents(url: url, resolvingAgainstBaseURL: false)
        if let server = components?.queryItems?.first(where: { $0.name == "server" })?.value, !server.isEmpty {
            pairServer = server
        }
        if let code = components?.queryItems?.first(where: { $0.name == "code" })?.value, !code.isEmpty {
            pairCode = code
            showPairing = true
            Task {
                await pair()
            }
        } else {
            showPairing = true
        }
    }

    func startAgentIfNeeded() {
        guard !isPairingNow else { return }
        startAgent()
    }

    private func startAgent() {
        if let existing = agentProcess, existing.isRunning {
            return
        }
        guard isPaired, let binary = agentBinaryURL() else {
            return
        }

        let process = Process()
        process.executableURL = binary
        process.arguments = ["run"]
        process.environment = Self.agentEnvironment()
        process.standardOutput = Pipe()
        process.standardError = Pipe()
        process.terminationHandler = { [weak self] ended in
            let pid = ended.processIdentifier
            Task { @MainActor in
                // A new agent may have been started since.
                if self?.agentProcess?.processIdentifier == pid {
                    self?.agentProcess = nil
                }
            }
        }

        do {
            try process.run()
            agentProcess = process
        } catch {
            errorMessage = "Could not start skrin-agent: \(error.localizedDescription)"
        }
    }

    func stopAgent() {
        eventTask?.cancel()
        eventTask = nil
        if let process = agentProcess, process.isRunning {
            process.terminate()
        }
        agentProcess = nil
        Self.stopHelper()
    }

    /// Returns false if the agent is still running after a while. Waits without blocking the menu.
    private func stopAgentForPairing() async -> Bool {
        let process = agentProcess
        if let process, process.isRunning {
            process.terminate()
        }
        guard await Task.detached(operation: { Self.stopHelper() }).value else { return false }

        // The agent may also be one outside this app.
        let deadline = Date().addingTimeInterval(8)
        while let process, process.isRunning {
            if Date() >= deadline { return false }
            try? await Task.sleep(nanoseconds: 100_000_000)
        }
        agentProcess = nil
        return true
    }

    /// Stops the helper inside this app, also one left by an earlier launch, and waits for it.
    /// Otherwise an updated app would find the old helper still running and use that.
    /// Returns false if it is still running after 8 seconds.
    @discardableResult
    private nonisolated static func stopHelper() -> Bool {
        let helper = Bundle.main.bundleURL.appendingPathComponent("Contents/MacOS/skrin-agent").path
        let pattern = "^" + NSRegularExpression.escapedPattern(for: helper)
        runTool("/usr/bin/pkill", ["-f", pattern])

        let deadline = Date().addingTimeInterval(8)
        while runTool("/usr/bin/pgrep", ["-f", pattern]) {
            if Date() >= deadline { return false }
            usleep(100_000)
        }
        return true
    }

    @discardableResult
    private nonisolated static func runTool(_ path: String, _ arguments: [String]) -> Bool {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: path)
        process.arguments = arguments
        process.standardOutput = FileHandle.nullDevice
        guard (try? process.run()) != nil else { return false }
        process.waitUntilExit()
        return process.terminationStatus == 0
    }

    func setLaunchAtLogin(_ enabled: Bool) {
        errorMessage = nil
        do {
            if enabled {
                try SMAppService.mainApp.register()
            } else {
                try SMAppService.mainApp.unregister()
            }
            launchAtLogin = (SMAppService.mainApp.status == .enabled)
        } catch {
            launchAtLogin = (SMAppService.mainApp.status == .enabled)
            errorMessage = "Could not update launch at login: \(error.localizedDescription)"
        }
    }

    func openInBrowser() {
        let raw = status?.serverURL ?? pairServer
        if let url = URL(string: raw) {
            NSWorkspace.shared.open(url)
        }
    }

    func openFolder(_ path: String) {
        NSWorkspace.shared.open(URL(fileURLWithPath: path))
    }

    /// Shows a file in Finder, or the closest folder there is if it isn't on this Mac.
    func showInFinder(_ path: String, in folder: AgentFolder) {
        var url = URL(fileURLWithPath: folder.path).appendingPathComponent(path)
        if FileManager.default.fileExists(atPath: url.path) {
            NSWorkspace.shared.activateFileViewerSelecting([url])
            return
        }
        while !FileManager.default.fileExists(atPath: url.path), url.path != "/" {
            url.deleteLastPathComponent()
        }
        NSWorkspace.shared.open(url)
    }

    func openFolderInBrowser(_ folder: AgentFolder) {
        let candidate = (status?.serverURL.isEmpty == false ? status?.serverURL : nil) ?? pairServer
        let base = candidate.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        if let url = URL(string: "\(base)/folders/\(folder.id)") {
            NSWorkspace.shared.open(url)
        }
    }

    func chooseFolder(prompt: String, initialPath: String? = nil) -> String? {
        NSApp.activate(ignoringOtherApps: true)
        let panel = NSOpenPanel()
        panel.title = prompt
        panel.prompt = "Choose"
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        panel.canCreateDirectories = true
        panel.allowsMultipleSelection = false
        if let initialPath, !initialPath.isEmpty {
            panel.directoryURL = URL(fileURLWithPath: initialPath)
        } else {
            panel.directoryURL = FileManager.default.homeDirectoryForCurrentUser
        }
        return panel.runModal() == .OK ? panel.url?.path : nil
    }

    func inspectFolder(path: String) async throws -> FolderInspection {
        var components = URLComponents(url: apiBase.appendingPathComponent("api/folders/inspect"), resolvingAgainstBaseURL: false)!
        components.queryItems = [URLQueryItem(name: "path", value: path)]
        var request = try agentRequest(components.url!)
        request.timeoutInterval = 5
        let (data, response) = try await URLSession.shared.data(for: request)
        if (response as? HTTPURLResponse)?.statusCode == 401 {
            throw Self.notReady
        }
        guard let http = response as? HTTPURLResponse, http.statusCode == 200 else {
            throw NSError(domain: "SkrinAgent", code: 1, userInfo: [NSLocalizedDescriptionKey: "Could not inspect folder."])
        }
        return try JSONDecoder().decode(FolderInspection.self, from: data)
    }

    func mapVolume(id: Int64, path: String) async -> Bool {
        await sendFolderAction(
            endpoint: "api/folders/map",
            body: ["id": id, "path": path],
            fallbackError: "Could not map folder."
        )
    }

    func createVolume(name: String, kind: String, path: String) async -> Bool {
        await sendFolderAction(
            endpoint: "api/folders/create",
            body: ["name": name, "kind": kind, "path": path],
            fallbackError: "Could not create folder."
        )
    }

    func unmapVolume(id: Int64) async -> Bool {
        await sendFolderAction(
            endpoint: "api/folders/unmap",
            body: ["id": id],
            fallbackError: "Could not unlink folder."
        )
    }

    func deleteVolume(id: Int64) async -> Bool {
        await sendFolderAction(
            endpoint: "api/folders/delete",
            body: ["id": id],
            fallbackError: "Could not delete folder."
        )
    }

    func retryFolder(id: Int64) async -> Bool {
        await sendFolderAction(
            endpoint: "api/folders/retry",
            body: ["id": id],
            fallbackError: "Could not try again."
        )
    }

    private func sendFolderAction(endpoint: String, body: [String: Any], fallbackError: String) async -> Bool {
        isBusy = true
        errorMessage = nil
        defer { isBusy = false }

        do {
            var request = try agentRequest(apiBase.appendingPathComponent(endpoint))
            request.httpMethod = "POST"
            request.timeoutInterval = 15
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = try? JSONSerialization.data(withJSONObject: body)
            let (data, response) = try await URLSession.shared.data(for: request)
            guard let http = response as? HTTPURLResponse else {
                errorMessage = fallbackError
                return false
            }
            if http.statusCode == 401 {
                errorMessage = Self.notReady.localizedDescription
                return false
            }
            if http.statusCode != 200 {
                let message = String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines)
                errorMessage = (message?.isEmpty == false) ? message! : fallbackError
                return false
            }
            status = try JSONDecoder().decode(AgentStatus.self, from: data)
            return true
        } catch {
            errorMessage = error.localizedDescription
            return false
        }
    }

    private static func agentEnvironment() -> [String: String] {
        var env = ProcessInfo.processInfo.environment
        // GUI apps on macOS start with a minimal PATH that omits Homebrew (/usr/local/bin on Intel, /opt/homebrew/bin on Apple Silicon).
        let extra = "/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"
        env["PATH"] = env["PATH"].map { "\($0):\(extra)" } ?? extra
        return env
    }

    private func runProcess(binary: URL, args: [String]) async throws {
        let env = Self.agentEnvironment()
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            DispatchQueue.global(qos: .userInitiated).async {
                let process = Process()
                process.executableURL = binary
                process.arguments = args
                process.environment = env
                let stderr = Pipe()
                process.standardOutput = Pipe()
                process.standardError = stderr

                do {
                    try process.run()
                    process.waitUntilExit()
                    if process.terminationStatus == 0 {
                        continuation.resume()
                    } else {
                        let data = stderr.fileHandleForReading.readDataToEndOfFile()
                        var message = String(data: data, encoding: .utf8)?
                            .trimmingCharacters(in: .whitespacesAndNewlines)
                        // The reason comes last, after anything Syncthing logged.
                        if let text = message, let prefix = text.range(of: "skrin-agent: ", options: .backwards) {
                            message = String(text[prefix.upperBound...])
                        }
                        continuation.resume(throwing: NSError(
                            domain: "SkrinAgent",
                            code: Int(process.terminationStatus),
                            userInfo: [NSLocalizedDescriptionKey: message?.isEmpty == false ? message! : "Pairing failed."]
                        ))
                    }
                } catch {
                    continuation.resume(throwing: error)
                }
            }
        }
    }
}
