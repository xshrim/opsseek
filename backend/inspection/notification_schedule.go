package inspection

import (
	"slices"
	"time"
)

func (rule NotificationRule) activeSchedule() NotificationSchedule {
	return NotificationSchedule{Days: rule.ActiveDays, Dates: rule.ActiveDates, DayNumbers: rule.ActiveDayNumbers, Ranges: rule.ActiveRanges}
}

func ruleIsActiveAtLocation(rule NotificationRule, now time.Time, location *time.Location) bool {
	return ruleScheduleReason(rule, now, location) == ""
}

func ruleScheduleReason(rule NotificationRule, now time.Time, location *time.Location) string {
	if location != nil {
		now = now.In(location)
	}
	// Both bounds apply to the local event date, even for overnight windows.
	day := now.Format(time.DateOnly)
	if rule.ValidFrom != "" && day < rule.ValidFrom {
		return "事件尚未进入通知规则的有效期限。"
	}
	if rule.ValidUntil != "" && day > rule.ValidUntil {
		return "事件已超出通知规则的有效期限。"
	}
	active := rule.activeSchedule()
	if len(active.Ranges) == 0 && rule.ActiveStart != "" {
		active.Ranges = []NotificationTimeRange{{Start: rule.ActiveStart, End: rule.ActiveEnd}}
	}
	if !active.matches(now) {
		return "命中的通知规则不在生效时段内。"
	}
	if rule.ExceptionSchedule.matches(now) {
		return "事件落在通知规则的例外时段内。"
	}
	return ""
}

func (schedule NotificationSchedule) matches(now time.Time) bool {
	if len(schedule.Days) == 0 {
		return false
	}
	if len(schedule.Ranges) == 0 {
		return schedule.dayMatches(now)
	}
	current := now.Format("15:04")
	for _, item := range schedule.Ranges {
		if item.Start == "" || item.End == "" {
			continue
		}
		candidate := now
		inside := false
		if item.Start < item.End {
			inside = current >= item.Start && current < item.End
		} else {
			inside = current >= item.Start || current < item.End
			if current < item.End {
				candidate = candidate.AddDate(0, 0, -1)
			}
		}
		if inside && schedule.dayMatches(candidate) {
			return true
		}
	}
	return false
}

func (schedule NotificationSchedule) dayMatches(now time.Time) bool {
	weekend := now.Weekday() == time.Saturday || now.Weekday() == time.Sunday
	for _, day := range schedule.Days {
		switch day {
		case "everyday":
			return true
		case "weekly":
			return slices.Contains(schedule.DayNumbers, (int(now.Weekday())+6)%7+1)
		case "monthly":
			return slices.Contains(schedule.DayNumbers, now.Day())
		case "workday":
			if !weekend {
				return true
			}
		case "non_workday":
			if weekend {
				return true
			}
		case "specific_date":
			if slices.Contains(schedule.Dates, now.Format("2006-01-02")) {
				return true
			}
		}
	}
	return false
}

func (schedule *NotificationSchedule) normalize(optional bool) error {
	if optional && len(schedule.Days) == 0 && len(schedule.Dates) == 0 && len(schedule.DayNumbers) == 0 && len(schedule.Ranges) == 0 {
		return nil
	}
	schedule.Days = distinctIDs(schedule.Days)
	schedule.Dates = distinctIDs(schedule.Dates)
	if len(schedule.Days) == 0 {
		return invalid("请选择日期模式")
	}
	limit := 0
	for _, day := range schedule.Days {
		switch day {
		case "everyday", "weekly", "monthly":
			if len(schedule.Days) != 1 {
				return invalid("每日、每周、每月不能与其他日期模式同时选择")
			}
			if day == "weekly" {
				limit = 7
			}
			if day == "monthly" {
				limit = 31
			}
		case "workday", "non_workday", "specific_date":
			// Older rules can combine weekday groups with individual dates.
		default:
			return invalid("日期模式无效")
		}
	}
	if limit > 0 {
		if len(schedule.DayNumbers) == 0 {
			return invalid("请至少选择一天")
		}
		for _, number := range schedule.DayNumbers {
			if number < 1 || number > limit {
				return invalid("所选日期超出范围")
			}
		}
		schedule.DayNumbers = slices.Clone(schedule.DayNumbers)
		slices.Sort(schedule.DayNumbers)
		schedule.DayNumbers = slices.Compact(schedule.DayNumbers)
	} else {
		schedule.DayNumbers = nil
	}
	if slices.Contains(schedule.Days, "specific_date") {
		if len(schedule.Dates) == 0 {
			return invalid("请至少选择一个日期")
		}
		for _, date := range schedule.Dates {
			if _, err := time.Parse(time.DateOnly, date); err != nil {
				return invalid("日期格式应为 YYYY-MM-DD")
			}
		}
	} else {
		schedule.Dates = []string{}
	}
	if len(schedule.Ranges) > 32 {
		return invalid("每组最多可配置 32 个时间段")
	}
	if schedule.Ranges == nil {
		schedule.Ranges = []NotificationTimeRange{}
	}
	for _, item := range schedule.Ranges {
		for _, clock := range []string{item.Start, item.End} {
			if _, err := time.Parse("15:04", clock); len(clock) != 5 || err != nil {
				return invalid("时间格式应为 HH:mm")
			}
		}
		if item.Start == item.End {
			return invalid("起止时间不能相同")
		}
	}
	return nil
}
