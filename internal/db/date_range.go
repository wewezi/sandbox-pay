package db

import "time"

// addDateRange 使用本地日历日期及下一日零点的排他上界；显式时间戳按 UTC 处理。
// column 必须是内部 SQL 标识符，不接受用户输入。
func addDateRange(w *Where, column, dateFrom, dateTo string, utcOffset int) {
	if dateFrom != "" {
		start := parseDateStart(dateFrom)
		if _, err := time.Parse("2006-01-02", dateFrom); err == nil {
			start = start.Add(-time.Duration(utcOffset) * time.Minute)
			w.Add("julianday("+column+") >= julianday(?)", toSQL(start))
		} else {
			w.Add(column+" >= ?", toSQL(start))
		}
	}
	if dateTo != "" {
		if end, err := time.Parse("2006-01-02", dateTo); err == nil {
			end = end.AddDate(0, 0, 1).Add(-time.Duration(utcOffset) * time.Minute)
			w.Add("julianday("+column+") < julianday(?)", toSQL(end))
		} else {
			w.Add(column+" <= ?", toSQL(parseDateEnd(dateTo)))
		}
	}
}
