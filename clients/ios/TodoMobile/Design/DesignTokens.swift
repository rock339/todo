import SwiftUI

/// 设计变量：与 Web 端 src/styles.css 的 --ds-* 一一对应。
/// 组件内禁止写死颜色与间距，统一从这里取；深色主题尚未实现（与 Web 0.1.0 一致）。
enum DS {

    enum Colors {
        static let bgBase = Color(hex: 0xF6F7F9)
        static let surface = Color(hex: 0xFFFFFF)
        static let surfaceSubtle = Color(hex: 0xF9FAFB)
        static let surfaceHover = Color(hex: 0xF2F4F7)
        static let textPrimary = Color(hex: 0x171A1F)
        static let textSecondary = Color(hex: 0x5F6672)
        static let textMuted = Color(hex: 0x8A919D)
        static let border = Color(hex: 0xE3E6EA)
        static let borderStrong = Color(hex: 0xD4D8DE)
        static let accent = Color(hex: 0x1688F8)
        static let accentHover = Color(hex: 0x0877E6)
        static let accentSoft = Color(hex: 0xEAF4FF)
        static let onAccent = Color(hex: 0xFFFFFF)
        static let danger = Color(hex: 0xA4262C)
        static let dangerSoft = Color(hex: 0xFDEAEA)
        static let warning = Color(hex: 0x986F0B)
        static let warningSoft = Color(hex: 0xFFF8E6)
        static let success = Color(hex: 0x2F7D32)
        static let successSoft = Color(hex: 0xE8F5E9)

        /// 清单颜色由服务端以十六进制字符串下发（与 Web 的 LIST_COLORS 一致）。
        static func fromHex(_ hex: String) -> Color {
            var value = hex.trimmingCharacters(in: .whitespacesAndNewlines)
            if value.hasPrefix("#") { value.removeFirst() }
            guard let raw = UInt32(value, radix: 16) else { return accent }
            return Color(hex: raw)
        }
    }

    enum Space {
        static let x1: CGFloat = 4
        static let x2: CGFloat = 8
        static let x3: CGFloat = 12
        static let x4: CGFloat = 16
        static let x6: CGFloat = 24
        static let x8: CGFloat = 32
        static let x10: CGFloat = 40
        static let x12: CGFloat = 48
    }

    enum Radius {
        static let r1: CGFloat = 4
        static let r2: CGFloat = 8
        static let r3: CGFloat = 12
        static let r4: CGFloat = 16
    }

    enum Size {
        /// 规范要求点击区域不小于 44×44。
        static let hitArea: CGFloat = 44
        static let icon: CGFloat = 24
        static let row: CGFloat = 56
        static let divider: CGFloat = 1
    }

    enum Fonts {
        static let caption = Font.system(size: 12)
        static let body = Font.system(size: 14)
        static let subtitle = Font.system(size: 16)
        static let title = Font.system(size: 20, weight: .semibold)
        static let display = Font.system(size: 32, weight: .semibold)
        /// 数值统一等宽 + tabular-nums。
        static let monoCaption = Font.system(size: 12, design: .monospaced).monospacedDigit()
        static let monoBody = Font.system(size: 14, design: .monospaced).monospacedDigit()
    }

    enum Motion {
        static let fast: Double = 0.12
        static let base: Double = 0.2
        static let slow: Double = 0.3
        static let standard = Animation.timingCurve(0.2, 0, 0, 1, duration: base)
    }
}

extension Color {
    init(hex: UInt32) {
        self.init(
            .sRGB,
            red: Double((hex >> 16) & 0xFF) / 255,
            green: Double((hex >> 8) & 0xFF) / 255,
            blue: Double(hex & 0xFF) / 255,
            opacity: 1
        )
    }
}

extension View {
    /// 卡片/行容器：统一背景、圆角与边框，避免各页面重复写样式。
    func dsCard() -> some View {
        padding(.horizontal, DS.Space.x3)
            .padding(.vertical, DS.Space.x2)
            .background(DS.Colors.surface)
            .clipShape(RoundedRectangle(cornerRadius: DS.Radius.r2, style: .continuous))
    }
}
