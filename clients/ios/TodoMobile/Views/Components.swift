import SwiftUI

struct SyncStatusBadge: View {
    let phase: SyncPhase

    var body: some View {
        HStack(spacing: DS.Space.x1) {
            Circle()
                .fill(dotColor)
                .frame(width: DS.Space.x2, height: DS.Space.x2)
            Text(phase.label)
                .font(DS.Fonts.caption)
                .foregroundStyle(DS.Colors.textSecondary)
        }
        .padding(.horizontal, DS.Space.x2)
        .padding(.vertical, DS.Space.x1)
        .background(DS.Colors.surfaceSubtle)
        .clipShape(Capsule())
    }

    private var dotColor: Color {
        switch phase {
        case .synced: return DS.Colors.success
        case .pending: return DS.Colors.warning
        case .syncing: return DS.Colors.accent
        case .error: return DS.Colors.danger
        case .signedOut: return DS.Colors.textMuted
        }
    }
}

/// 未完成数量：数值使用等宽字体 + tabular-nums。
struct CountBadge: View {
    let count: Int

    var body: some View {
        Text("\(count)")
            .font(DS.Fonts.monoCaption)
            .foregroundStyle(DS.Colors.textMuted)
    }
}
