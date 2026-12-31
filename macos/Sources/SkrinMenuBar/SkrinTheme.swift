import AppKit
import SwiftUI

enum SkrinSyncState: Equatable {
    case unpaired
    case starting
    case synced
    case syncing
    case scanning
    case paused
    case offline
    case error
}

/// Brand colors mirrored from `resources/css/app.css` so light and dark modes match the web app.
enum SkrinTheme {
    static let mutedForeground = dynamic(light: (92, 98, 109), dark: (155, 162, 174))

    static let primary = dynamic(light: (24, 95, 210), dark: (125, 177, 255))
    /// The one main button: ink on light, white on dark.
    static let action = dynamic(light: (23, 25, 30), dark: (239, 241, 244))
    static let actionForeground = dynamic(light: (255, 255, 255), dark: (20, 22, 26))

    /// The mark's two blues, from the top down. The same in light and dark.
    static let markFrom = Color(.sRGB, red: 111 / 255, green: 178 / 255, blue: 255 / 255)
    static let markTo = Color(.sRGB, red: 28 / 255, green: 98 / 255, blue: 214 / 255)

    static let up = dynamic(light: (27, 115, 72), dark: (107, 207, 156))
    static let down = dynamic(light: (201, 42, 42), dark: (255, 138, 128))
    static let downText = dynamic(light: (180, 35, 24), dark: (255, 138, 128))
    static let alert = dynamic(light: (180, 35, 24), dark: (155, 28, 28))
    static let alertForeground = Color(red: 1, green: 1, blue: 1)

    static let radiusMD: CGFloat = 8

    private static func dynamic(light: (CGFloat, CGFloat, CGFloat), dark: (CGFloat, CGFloat, CGFloat)) -> Color {
        Color(nsColor: NSColor(name: nil) { appearance in
            let isDark = appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
            let rgb = isDark ? dark : light
            return NSColor(srgbRed: rgb.0 / 255, green: rgb.1 / 255, blue: rgb.2 / 255, alpha: 1)
        })
    }
}

/// Exact curved-pocket keepsake box mark from `resources/images/brand/mark.svg` (24×24 viewBox).
enum SkrinMarkPath {
    static func topHalf() -> CGPath {
        let p = CGMutablePath()
        p.move(to: CGPoint(x: 3.57, y: 8.40))
        p.addArc(
            center: CGPoint(x: 8.50, y: 9.25),
            radius: 5.0,
            startAngle: -170.212 * .pi / 180,
            endAngle: -90 * .pi / 180,
            clockwise: false
        )
        p.addLine(to: CGPoint(x: 15.5, y: 4.25))
        p.addArc(
            center: CGPoint(x: 15.5, y: 9.25),
            radius: 5.0,
            startAngle: -90 * .pi / 180,
            endAngle: 0,
            clockwise: false
        )
        p.addLine(to: CGPoint(x: 20.5, y: 10.21))
        p.addQuadCurve(to: CGPoint(x: 3.57, y: 8.40), control: CGPoint(x: 12.0, y: 15.98))
        p.closeSubpath()
        return p
    }

    static func bottomHalf() -> CGPath {
        let p = CGMutablePath()
        p.move(to: CGPoint(x: 3.5, y: 10.79))
        p.addQuadCurve(to: CGPoint(x: 20.5, y: 12.39), control: CGPoint(x: 12.0, y: 17.47))
        p.addLine(to: CGPoint(x: 20.5, y: 14.75))
        p.addArc(
            center: CGPoint(x: 15.5, y: 14.75),
            radius: 5.0,
            startAngle: 0,
            endAngle: 90 * .pi / 180,
            clockwise: false
        )
        p.addLine(to: CGPoint(x: 8.5, y: 19.75))
        p.addArc(
            center: CGPoint(x: 8.5, y: 14.75),
            radius: 5.0,
            startAngle: 90 * .pi / 180,
            endAngle: 180 * .pi / 180,
            clockwise: false
        )
        p.closeSubpath()
        return p
    }

    static func combined(in rect: CGRect) -> CGPath {
        let s = min(rect.width, rect.height) / 24.0
        var transform = CGAffineTransform(
            translationX: rect.midX - 12.0 * s,
            y: rect.midY - 12.0 * s
        ).scaledBy(x: s, y: s)

        let combined = CGMutablePath()
        if let top = topHalf().copy(using: &transform) {
            combined.addPath(top)
        }
        if let bottom = bottomHalf().copy(using: &transform) {
            combined.addPath(bottom)
        }
        return combined
    }
}

struct SkrinMarkShape: Shape {
    func path(in rect: CGRect) -> Path {
        Path(SkrinMarkPath.combined(in: rect))
    }
}

/// The mark in its blue. The light falls over the whole box, and not over each half.
struct SkrinMark: View {
    var body: some View {
        LinearGradient(
            colors: [SkrinTheme.markFrom, SkrinTheme.markTo],
            // The box starts and ends a little inside its 24×24 frame.
            startPoint: UnitPoint(x: 0.5, y: 4.25 / 24),
            endPoint: UnitPoint(x: 0.5, y: 19.75 / 24)
        )
        .mask(SkrinMarkShape())
        .accessibilityHidden(true)
    }
}

/// Renders the Skrin mark as a crisp template `NSImage` for the macOS menu bar.
enum SkrinMenuBarIcon {
    static func image(for state: SkrinSyncState) -> NSImage {
        let size = NSSize(width: 18, height: 18)
        let img = NSImage(size: size, flipped: true) { bounds in
            guard let ctx = NSGraphicsContext.current?.cgContext else { return false }
            let iconRect = bounds.insetBy(dx: 0.5, dy: 0.5)
            let path = SkrinMarkPath.combined(in: iconRect)

            ctx.setFillColor(NSColor.black.cgColor)
            ctx.setStrokeColor(NSColor.black.cgColor)

            switch state {
            case .offline, .unpaired, .starting:
                ctx.addPath(path)
                ctx.setLineWidth(1.25)
                ctx.setLineJoin(.round)
                ctx.strokePath()
            case .synced:
                ctx.addPath(path)
                ctx.fillPath()
            case .syncing, .scanning:
                ctx.addPath(path)
                ctx.fillPath()
                drawBadgeCutout(in: ctx, center: CGPoint(x: 14.5, y: 14.5), radius: 3.1)
                ctx.setLineWidth(1.15)
                ctx.setLineCap(.round)
                ctx.addArc(
                    center: CGPoint(x: 14.5, y: 14.5),
                    radius: 2.0,
                    startAngle: -0.4 * .pi,
                    endAngle: 1.0 * .pi,
                    clockwise: false
                )
                ctx.strokePath()
            case .paused:
                ctx.addPath(path)
                ctx.fillPath()
                drawBadgeCutout(in: ctx, center: CGPoint(x: 14.5, y: 14.5), radius: 3.1)
                ctx.fill(CGRect(x: 12.9, y: 12.6, width: 1.25, height: 3.8))
                ctx.fill(CGRect(x: 14.85, y: 12.6, width: 1.25, height: 3.8))
            case .error:
                ctx.addPath(path)
                ctx.fillPath()
                drawBadgeCutout(in: ctx, center: CGPoint(x: 14.5, y: 14.5), radius: 3.1)
                ctx.fill(CGRect(x: 13.85, y: 12.2, width: 1.3, height: 2.6))
                ctx.fillEllipse(in: CGRect(x: 13.85, y: 15.35, width: 1.3, height: 1.3))
            }

            return true
        }
        img.isTemplate = true
        return img
    }

    private static func drawBadgeCutout(in ctx: CGContext, center: CGPoint, radius: CGFloat) {
        ctx.saveGState()
        ctx.setBlendMode(.clear)
        ctx.fillEllipse(in: CGRect(x: center.x - radius, y: center.y - radius, width: radius * 2, height: radius * 2))
        ctx.restoreGState()
    }
}

struct SkrinStatusDot: View {
    let state: SkrinSyncState

    var body: some View {
        switch state {
        case .synced:
            Circle()
                .fill(SkrinTheme.up)
                .frame(width: 7, height: 7)
        case .error:
            Circle()
                .fill(SkrinTheme.down)
                .frame(width: 7, height: 7)
        case .syncing, .scanning, .starting:
            ProgressView()
                .controlSize(.mini)
                .scaleEffect(0.75)
                .frame(width: 10, height: 10)
        case .paused:
            Image(systemName: "pause.circle")
                .font(.system(size: 10, weight: .medium))
                .foregroundStyle(SkrinTheme.mutedForeground)
        case .offline, .unpaired:
            Circle()
                .strokeBorder(SkrinTheme.mutedForeground, lineWidth: 1.4)
                .frame(width: 7, height: 7)
        }
    }
}

struct SkrinAlertBanner: View {
    let message: String
    var onDismiss: (() -> Void)? = nil

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.system(size: 12))
                .foregroundStyle(SkrinTheme.downText)
                .padding(.top, 1)

            Text(message)
                .font(.caption)
                .foregroundStyle(SkrinTheme.downText)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)

            if let onDismiss {
                Button(action: onDismiss) {
                    Image(systemName: "xmark")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(SkrinTheme.downText.opacity(0.8))
                        .frame(width: 18, height: 18)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Dismiss error")
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .background(SkrinTheme.down.opacity(0.09), in: RoundedRectangle(cornerRadius: SkrinTheme.radiusMD))
        .overlay(
            RoundedRectangle(cornerRadius: SkrinTheme.radiusMD)
                .strokeBorder(SkrinTheme.down.opacity(0.28), lineWidth: 1)
        )
    }
}

/// What's going on in a synced folder, at the end of its row. "Shared" when there's nothing to say.
struct SkrinFolderAccessory: View {
    let folder: AgentFolder

    var body: some View {
        if folder.isSynced && folder.hasError {
            Image(systemName: "exclamationmark.circle.fill")
                .foregroundStyle(SkrinTheme.down)
                .accessibilityHidden(true)
        } else if folder.isSynced && folder.state == "syncing" {
            ProgressView(value: Double(max(0, min(100, folder.progress ?? 0))), total: 100)
                .progressViewStyle(.circular)
                .controlSize(.small)
        } else if folder.isSynced && folder.isActivelySyncing {
            ProgressView()
                .controlSize(.small)
        } else if folder.isShared {
            Text("Shared")
                .font(.subheadline)
                .foregroundStyle(.secondary)
        }
    }
}

enum SkrinFormat {
    private static let isoWithFractional: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()

    private static let isoStandard: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        return f
    }()

    private static let relativeFormatter: RelativeDateTimeFormatter = {
        let f = RelativeDateTimeFormatter()
        f.unitsStyle = .short
        return f
    }()

    static func shortPath(_ path: String) -> String {
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        if path == home {
            return "~"
        }
        if path.hasPrefix(home + "/") {
            return "~" + path.dropFirst(home.count)
        }
        return path
    }

    static func relativeTime(from iso: String) -> String? {
        let trimmed = iso.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        guard let date = isoWithFractional.date(from: trimmed) ?? isoStandard.date(from: trimmed) else {
            return nil
        }
        let elapsed = Date().timeIntervalSince(date)
        if elapsed < 45 {
            return "Just now"
        }
        return relativeFormatter.localizedString(for: date, relativeTo: Date())
    }

    static func bytes(_ count: Int64) -> String {
        ByteCountFormatter.string(fromByteCount: count, countStyle: .file)
    }

    static func serverHost(from raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let url = URL(string: trimmed), let host = url.host else {
            return trimmed
        }
        if let port = url.port, port != 80 && port != 443 {
            return "\(host):\(port)"
        }
        return host
    }
}
