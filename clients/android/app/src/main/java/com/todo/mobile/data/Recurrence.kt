package com.todo.mobile.data

import java.time.LocalDate
import java.time.YearMonth

/**
 * 与 src/recurrence.ts 等价的重复规则推进。
 * 服务端只存 JSON，不解释规则；下一实例由客户端计算，因此三端必须保持同一套算法。
 */
object RecurrenceRules {

    val OPTIONS = listOf(
        "none" to "不重复",
        "daily" to "每天",
        "weekdays" to "每个工作日",
        "weekly" to "每周",
        "monthly" to "每月",
        "yearly" to "每年",
    )

    private val SIMPLE_KINDS = setOf("daily", "weekdays", "weekly", "monthly", "yearly")
    private val UNITS = setOf("day", "week", "month", "year")

    fun ruleOf(option: String): Recurrence? = when (option) {
        "none" -> null
        in SIMPLE_KINDS -> Recurrence(kind = option)
        else -> null
    }

    fun optionOf(rule: Recurrence?): String = when {
        rule == null -> "none"
        rule.kind in SIMPLE_KINDS -> rule.kind
        else -> "custom"
    }

    fun label(rule: Recurrence?): String = when {
        rule == null -> "不重复"
        rule.kind == "custom" -> {
            val unit = when (rule.unit) {
                "day" -> "天"
                "week" -> "周"
                "month" -> "月"
                "year" -> "年"
                else -> ""
            }
            "每 ${(rule.interval ?: 1).coerceIn(1, 999)} $unit"
        }
        rule.kind == "daily" -> "每天"
        rule.kind == "weekdays" -> "每个工作日"
        rule.kind == "weekly" -> "每周"
        rule.kind == "monthly" -> "每月"
        rule.kind == "yearly" -> "每年"
        else -> rule.kind
    }

    /** 仅保留可识别的规则；未知 kind 原样返回，避免破坏其他端写入的数据。 */
    fun normalize(rule: Recurrence?): Recurrence? {
        if (rule == null) return null
        val anchor = rule.anchorDay?.takeIf { it in 1..31 }
        if (rule.kind in SIMPLE_KINDS) return Recurrence(kind = rule.kind, anchorDay = anchor)
        if (rule.kind == "custom" && rule.unit in UNITS) {
            val interval = (rule.interval ?: 1).coerceIn(1, 999)
            return Recurrence(kind = "custom", interval = interval, unit = rule.unit, anchorDay = anchor)
        }
        return rule
    }

    private fun usesMonthAnchor(rule: Recurrence): Boolean = when (rule.kind) {
        "monthly", "yearly" -> true
        "custom" -> rule.unit == "month" || rule.unit == "year"
        else -> false
    }

    /** 把当前截止日的"日"固化为锚点，避免月末任务逐月漂移。 */
    fun withAnchor(rule: Recurrence?, dueDate: String): Recurrence? {
        if (rule == null || !usesMonthAnchor(rule) || rule.anchorDay != null) return rule
        val date = parseDateKey(dueDate) ?: return rule
        return rule.copy(anchorDay = date.dayOfMonth)
    }
    /** 已到期的任务完成后，返回下一次应该出现的截止日期。 */
    fun nextOccurrenceDate(dueDate: String, rule: Recurrence?): String {
        if (rule == null) return dueDate
        val base = parseDateKey(dueDate) ?: return dueDate
        val anchor = rule.anchorDay?.takeIf { it in 1..31 }
        return when (rule.kind) {
            "daily" -> addDays(dueDate, 1)
            "weekdays" -> {
                var next = base.plusDays(1)
                while (next.dayOfWeek.value == 6 || next.dayOfWeek.value == 7) {
                    next = next.plusDays(1)
                }
                next.toDateKey()
            }
            "weekly" -> addDays(dueDate, 7)
            "monthly" -> addMonthsClamped(base, 1, anchor)
            "yearly" -> addMonthsClamped(base, 12, anchor)
            "custom" -> {
                val interval = (rule.interval ?: 1).coerceIn(1, 999).toLong()
                when (rule.unit) {
                    "day" -> addDays(dueDate, interval)
                    "week" -> addDays(dueDate, interval * 7)
                    "month" -> addMonthsClamped(base, interval, anchor)
                    "year" -> addMonthsClamped(base, interval * 12, anchor)
                    else -> dueDate
                }
            }
            else -> dueDate
        }
    }

    /** 月末钳制：1 月 31 日 + 1 个月 = 2 月最后一天；有锚点时按锚点日回填。 */
    private fun addMonthsClamped(date: LocalDate, months: Long, anchorDay: Int?): String {
        val target = date.plusMonths(months)
        val lastDay = YearMonth.from(target).lengthOfMonth()
        val day = (anchorDay ?: date.dayOfMonth).coerceAtMost(lastDay)
        return target.withDayOfMonth(day).toDateKey()
    }
}
