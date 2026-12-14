import Foundation

/// 与 src/recurrence.ts 等价的重复规则推进；服务端只存 JSON，不解释规则。
enum RecurrenceRules {

    static let options: [(value: String, label: String)] = [
        ("none", "不重复"),
        ("daily", "每天"),
        ("weekdays", "每个工作日"),
        ("weekly", "每周"),
        ("monthly", "每月"),
        ("yearly", "每年"),
    ]

    static let simpleKinds: Set<String> = ["daily", "weekdays", "weekly", "monthly", "yearly"]
    static let units: Set<String> = ["day", "week", "month", "year"]

    static func rule(for option: String) -> Recurrence? {
        simpleKinds.contains(option) ? Recurrence(kind: option) : nil
    }

    static func option(for rule: Recurrence?) -> String {
        guard let rule else { return "none" }
        return simpleKinds.contains(rule.kind) ? rule.kind : "custom"
    }

    static func label(_ rule: Recurrence?) -> String {
        guard let rule else { return "不重复" }
        if rule.kind == "custom" {
            let unitLabel: String
            switch rule.unit {
            case "day": unitLabel = "天"
            case "week": unitLabel = "周"
            case "month": unitLabel = "月"
            case "year": unitLabel = "年"
            default: unitLabel = ""
            }
            return "每 \(min(999, max(1, rule.interval ?? 1))) \(unitLabel)"
        }
        switch rule.kind {
        case "daily": return "每天"
        case "weekdays": return "每个工作日"
        case "weekly": return "每周"
        case "monthly": return "每月"
        case "yearly": return "每年"
        default: return rule.kind
        }
    }

    /// 只规范化可识别规则；未知 kind 原样保留，避免破坏其他端写入的数据。
    static func normalize(_ rule: Recurrence?) -> Recurrence? {
        guard let rule else { return nil }
        let anchor = rule.anchorDay.flatMap { (1...31).contains($0) ? $0 : nil }
        if simpleKinds.contains(rule.kind) {
            return Recurrence(kind: rule.kind, anchorDay: anchor)
        }
        if rule.kind == "custom", let unit = rule.unit, units.contains(unit) {
            return Recurrence(
                kind: "custom",
                interval: min(999, max(1, rule.interval ?? 1)),
                unit: unit,
                anchorDay: anchor
            )
        }
        return rule
    }

    private static func usesMonthAnchor(_ rule: Recurrence) -> Bool {
        if rule.kind == "monthly" || rule.kind == "yearly" { return true }
        return rule.kind == "custom" && (rule.unit == "month" || rule.unit == "year")
    }

    /// 把当前截止日的"日"固化为锚点，避免月末任务逐月漂移。
    static func withAnchor(_ rule: Recurrence?, dueDate: String) -> Recurrence? {
        guard let rule, usesMonthAnchor(rule), rule.anchorDay == nil,
              let date = DateKeys.parse(dueDate) else { return rule }
        var anchored = rule
        anchored.anchorDay = DateKeys.calendar.component(.day, from: date)
        return anchored
    }

    static func nextOccurrenceDate(_ dueDate: String, rule: Recurrence?) -> String {
        guard let rule else { return dueDate }
        let anchor = rule.anchorDay.flatMap { (1...31).contains($0) ? $0 : nil }
        switch rule.kind {
        case "daily":
            return DateKeys.addDays(dueDate, 1)
        case "weekdays":
            var next = DateKeys.addDays(dueDate, 1)
            for _ in 0..<7 {
                guard let date = DateKeys.parse(next) else { return next }
                let weekday = DateKeys.calendar.component(.weekday, from: date)
                if weekday != 1 && weekday != 7 { return next }
                next = DateKeys.addDays(next, 1)
            }
            return next
        case "weekly":
            return DateKeys.addDays(dueDate, 7)
        case "monthly":
            return addMonthsClamped(dueDate, months: 1, anchorDay: anchor)
        case "yearly":
            return addMonthsClamped(dueDate, months: 12, anchorDay: anchor)
        case "custom":
            let interval = min(999, max(1, rule.interval ?? 1))
            switch rule.unit {
            case "day": return DateKeys.addDays(dueDate, interval)
            case "week": return DateKeys.addDays(dueDate, interval * 7)
            case "month": return addMonthsClamped(dueDate, months: interval, anchorDay: anchor)
            case "year": return addMonthsClamped(dueDate, months: interval * 12, anchorDay: anchor)
            default: return dueDate
            }
        default:
            return dueDate
        }
    }

    /// 月末钳制：1 月 31 日 + 1 个月 = 2 月最后一天；有锚点时按锚点日回填。
    private static func addMonthsClamped(_ key: String, months: Int, anchorDay: Int?) -> String {
        guard let date = DateKeys.parse(key) else { return key }
        let calendar = DateKeys.calendar
        guard let target = calendar.date(byAdding: .month, value: months, to: date) else { return key }
        let daysInTarget = calendar.range(of: .day, in: .month, for: target)?.count ?? 28
        let preferred = anchorDay ?? calendar.component(.day, from: date)
        let day = min(preferred, daysInTarget)
        var components = calendar.dateComponents([.year, .month], from: target)
        components.day = day
        guard let clamped = calendar.date(from: components) else { return key }
        return DateKeys.key(from: clamped)
    }
}
