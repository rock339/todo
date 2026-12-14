import Foundation

/// 日期键工具：与 src/date.ts 使用同一套 `YYYY-MM-DD` 语义（按设备本地时区）。
enum DateKeys {

    static var calendar: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = .current
        return calendar
    }

    static let keyFormatter: DateFormatter = {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.timeZone = .current
        formatter.dateFormat = "yyyy-MM-dd"
        return formatter
    }()

    static func key(from date: Date) -> String {
        keyFormatter.string(from: date)
    }

    static func todayKey(_ now: Date = Date()) -> String {
        key(from: now)
    }

    static func parse(_ key: String) -> Date? {
        guard key.count == 10 else { return nil }
        guard let date = keyFormatter.date(from: key) else { return nil }
        return keyFormatter.string(from: date) == key ? date : nil
    }

    static func isDateKey(_ value: String?) -> Bool {
        guard let value else { return false }
        return parse(value) != nil
    }

    static func addDays(_ key: String, _ days: Int) -> String {
        guard let date = parse(key) else { return todayKey() }
        guard let next = calendar.date(byAdding: .day, value: days, to: date) else { return key }
        return self.key(from: next)
    }

    /// 与 Web 端一致的截止日期文案：今天 / 明天 / 昨天 / M月d日 / yyyy年M月d日。
    static func formatDueLabel(_ key: String, today: String = todayKey()) -> String {
        if key == today { return "今天" }
        if key == addDays(today, 1) { return "明天" }
        if key == addDays(today, -1) { return "昨天" }
        guard let date = parse(key) else { return key }
        let calendar = self.calendar
        let month = calendar.component(.month, from: date)
        let day = calendar.component(.day, from: date)
        let year = calendar.component(.year, from: date)
        let todayYear = parse(today).map { calendar.component(.year, from: $0) }
        if let todayYear, todayYear != year {
            return "\(year)年\(month)月\(day)日"
        }
        return "\(month)月\(day)日"
    }

    static func timeLabel(_ millis: Int64) -> String {
        let date = Date(timeIntervalSince1970: Double(millis) / 1000)
        let calendar = self.calendar
        let hour = calendar.component(.hour, from: date)
        let minute = calendar.component(.minute, from: date)
        return String(format: "%02d:%02d", hour, minute)
    }

    static func formatDateTime(_ millis: Int64) -> String {
        let date = Date(timeIntervalSince1970: Double(millis) / 1000)
        return "\(formatDueLabel(key(from: date))) \(timeLabel(millis))"
    }

    /// 截止日当天 23:59:59 的时间戳，用于判断逾期。
    static func endOfDayMillis(_ key: String) -> Int64 {
        guard let date = parse(key) else { return .max }
        let startOfNext = calendar.date(byAdding: .day, value: 1, to: date) ?? date
        return Int64(startOfNext.timeIntervalSince1970 * 1000) - 1
    }

    static func isOverdue(_ key: String?, now: Date = Date()) -> Bool {
        guard let key else { return false }
        return endOfDayMillis(key) < Int64(now.timeIntervalSince1970 * 1000)
    }

    /// 把时间戳的“时分”平移到另一天，用于重复任务推进提醒时间。
    static func shift(_ millis: Int64, to dateKey: String) -> Int64? {
        guard let date = parse(dateKey) else { return nil }
        let time = Date(timeIntervalSince1970: Double(millis) / 1000)
        let calendar = self.calendar
        var components = calendar.dateComponents([.year, .month, .day], from: date)
        components.hour = calendar.component(.hour, from: time)
        components.minute = calendar.component(.minute, from: time)
        guard let shifted = calendar.date(from: components) else { return nil }
        return Int64(shifted.timeIntervalSince1970 * 1000)
    }
}
