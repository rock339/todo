package com.todo.mobile.data

import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter

private val DATE_KEY_FORMAT = DateTimeFormatter.ofPattern("yyyy-MM-dd")
private val WEEKDAYS = listOf("日", "一", "二", "三", "四", "五", "六")

fun LocalDate.toDateKey(): String = format(DATE_KEY_FORMAT)

fun todayKey(): String = LocalDate.now().toDateKey()

fun parseDateKey(key: String): LocalDate? {
    if (!Regex("^\\d{4}-\\d{2}-\\d{2}$").matches(key)) return null
    return runCatching { LocalDate.parse(key, DATE_KEY_FORMAT) }.getOrNull()
}

fun isDateKey(value: String?): Boolean = value != null && parseDateKey(value) != null

fun addDays(key: String, days: Long): String {
    val date = parseDateKey(key) ?: LocalDate.now()
    return date.plusDays(days).toDateKey()
}

/** 与 src/date.ts 的 formatDueLabel 文案保持一致。 */
fun formatDueLabel(key: String, today: String = todayKey()): String {
    if (key == today) return "今天"
    if (key == addDays(today, 1)) return "明天"
    if (key == addDays(today, -1)) return "昨天"
    val date = parseDateKey(key) ?: return key
    val todayDate = parseDateKey(today)
    val sameYear = todayDate == null || date.year == todayDate.year
    return if (sameYear) "${date.monthValue}月${date.dayOfMonth}日" else "${date.year}年${date.monthValue}月${date.dayOfMonth}日"
}

fun formatDateTime(timestamp: Long): String {
    val date = java.time.Instant.ofEpochMilli(timestamp).atZone(ZoneId.systemDefault()).toLocalDate()
    val time = java.time.Instant.ofEpochMilli(timestamp).atZone(ZoneId.systemDefault()).toLocalTime()
    return "${formatDueLabel(date.toDateKey())} ${String.format("%02d:%02d", time.hour, time.minute)}"
}

/** 截止日期 → 当天 23:59 的毫秒时间戳，用于判断是否逾期。 */
fun endOfDayMillis(key: String): Long {
    val date = parseDateKey(key) ?: return Long.MAX_VALUE
    return date.plusDays(1).atStartOfDay(ZoneId.systemDefault()).toInstant().toEpochMilli() - 1
}

fun isOverdue(key: String?): Boolean = key != null && endOfDayMillis(key) < System.currentTimeMillis()
