package leave

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

type Units int

func (u Units) Days() float64 { return float64(u) / 2 }

type DayPart string

const (
	FullDay   DayPart = "full"
	Morning   DayPart = "am"
	Afternoon DayPart = "pm"
)

type RequestStatus string

const (
	RequestPending   RequestStatus = "pending"
	RequestApproved  RequestStatus = "approved"
	RequestWithdrawn RequestStatus = "withdrawn"
)

type Calendar interface {
	IsWorkday(time.Time) bool
}

type WorkCalendar struct {
	holidays map[string]struct{}
	workdays map[string]struct{}
}

func NewWorkCalendar(holidays, workdays []time.Time) *WorkCalendar {
	c := &WorkCalendar{holidays: make(map[string]struct{}), workdays: make(map[string]struct{})}
	for _, day := range holidays {
		c.holidays[dateKey(day)] = struct{}{}
	}
	for _, day := range workdays {
		c.workdays[dateKey(day)] = struct{}{}
	}
	return c
}

func (c *WorkCalendar) IsWorkday(day time.Time) bool {
	key := dateKey(day)
	if _, ok := c.workdays[key]; ok {
		return true
	}
	if _, ok := c.holidays[key]; ok {
		return false
	}
	return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday
}

type Clock func() time.Time

type QuotaConfig struct {
	EmployeeID       string `json:"employee_id"`
	LeaveType        string `json:"leave_type"`
	Year             int    `json:"year"`
	AnnualLimitUnits Units  `json:"annual_limit_units"`
	InitialUnits     Units  `json:"initial_units"`
	MonthlyUnits     Units  `json:"monthly_units"`
}

type Quota struct {
	EmployeeID       string `json:"employee_id"`
	LeaveType        string `json:"leave_type"`
	Year             int    `json:"year"`
	AnnualLimitUnits Units  `json:"annual_limit_units"`
	InitialUnits     Units  `json:"initial_units"`
	MonthlyUnits     Units  `json:"monthly_units"`
	EarnedUnits      Units  `json:"earned_units"`
	CarriedUnits     Units  `json:"carried_units"`
	ReservedUnits    Units  `json:"reserved_units"`
	UsedUnits        Units  `json:"used_units"`
	AccruedThrough   int    `json:"accrued_through_month"`
	Closed           bool   `json:"closed"`
}

func (q Quota) AvailableUnits() Units {
	return q.EarnedUnits + q.CarriedUnits - q.ReservedUnits - q.UsedUnits
}

func (q Quota) MarshalJSON() ([]byte, error) {
	type quotaJSON Quota
	return json.Marshal(struct {
		quotaJSON
		AvailableUnits Units `json:"available_units"`
	}{quotaJSON: quotaJSON(q), AvailableUnits: q.AvailableUnits()})
}

type LeaveDay struct {
	Date string  `json:"date"`
	Part DayPart `json:"part"`
}

type LeaveRequest struct {
	ID          string        `json:"id"`
	EmployeeID  string        `json:"employee_id"`
	LeaveType   string        `json:"leave_type"`
	Days        []LeaveDay    `json:"days"`
	Allocations map[int]Units `json:"allocations"`
	TotalUnits  Units         `json:"total_units"`
	Status      RequestStatus `json:"status"`
	CreatedAt   time.Time     `json:"created_at"`
	ApprovedAt  *time.Time    `json:"approved_at,omitempty"`
	WithdrawnAt *time.Time    `json:"withdrawn_at,omitempty"`
	fingerprint string
}

type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func IsCode(err error, code string) bool {
	var target *Error
	return errors.As(err, &target) && target.Code == code
}

type quotaKey struct {
	employeeID string
	leaveType  string
	year       int
}

type carryoverRecord struct {
	maxUnits     Units
	carriedUnits Units
}

type Service struct {
	mu         sync.RWMutex
	calendar   Calendar
	now        Clock
	quotas     map[quotaKey]*Quota
	requests   map[string]*LeaveRequest
	carryovers map[quotaKey]carryoverRecord
}

func NewService(calendar Calendar, now Clock) *Service {
	if calendar == nil {
		calendar = NewWorkCalendar(nil, nil)
	}
	if now == nil {
		now = time.Now
	}
	return &Service{
		calendar:   calendar,
		now:        now,
		quotas:     make(map[quotaKey]*Quota),
		requests:   make(map[string]*LeaveRequest),
		carryovers: make(map[quotaKey]carryoverRecord),
	}
}

func (s *Service) ConfigureQuota(config QuotaConfig) (Quota, error) {
	config.EmployeeID = strings.TrimSpace(config.EmployeeID)
	config.LeaveType = strings.TrimSpace(config.LeaveType)
	if config.EmployeeID == "" || config.LeaveType == "" || config.Year < 2000 || config.Year > 9999 {
		return Quota{}, domainError("invalid_argument", "员工、假种和年份必须有效")
	}
	if config.AnnualLimitUnits < 0 || config.InitialUnits < 0 || config.MonthlyUnits < 0 || config.InitialUnits > config.AnnualLimitUnits {
		return Quota{}, domainError("invalid_argument", "额度不能为负且初始额度不能超过年度上限")
	}
	key := quotaKey{config.EmployeeID, config.LeaveType, config.Year}
	s.mu.Lock()
	defer s.mu.Unlock()
	if current, ok := s.quotas[key]; ok {
		if current.AnnualLimitUnits == config.AnnualLimitUnits && current.InitialUnits == config.InitialUnits && current.MonthlyUnits == config.MonthlyUnits {
			return *current, nil
		}
		return Quota{}, domainError("conflict", "该年度额度已经配置")
	}
	quota := &Quota{
		EmployeeID:       config.EmployeeID,
		LeaveType:        config.LeaveType,
		Year:             config.Year,
		AnnualLimitUnits: config.AnnualLimitUnits,
		InitialUnits:     config.InitialUnits,
		MonthlyUnits:     config.MonthlyUnits,
		EarnedUnits:      config.InitialUnits,
	}
	s.quotas[key] = quota
	return *quota, nil
}

func (s *Service) AccrueThrough(employeeID, leaveType string, year, month int) (Quota, error) {
	if month < 1 || month > 12 {
		return Quota{}, domainError("invalid_argument", "月份必须在 1 到 12 之间")
	}
	now := s.now().UTC()
	if year > now.Year() || (year == now.Year() && month > int(now.Month())) {
		return Quota{}, domainError("conflict", "不能提前累积未来月份额度")
	}
	key := quotaKey{strings.TrimSpace(employeeID), strings.TrimSpace(leaveType), year}
	s.mu.Lock()
	defer s.mu.Unlock()
	quota, ok := s.quotas[key]
	if !ok {
		return Quota{}, domainError("not_found", "额度不存在")
	}
	if quota.Closed {
		return Quota{}, domainError("conflict", "已结转年度不能继续累积")
	}
	if month <= quota.AccruedThrough {
		return *quota, nil
	}
	earned := quota.InitialUnits + Units(month)*quota.MonthlyUnits
	if earned > quota.AnnualLimitUnits {
		earned = quota.AnnualLimitUnits
	}
	quota.EarnedUnits = earned
	quota.AccruedThrough = month
	return *quota, nil
}

func (s *Service) GetQuota(employeeID, leaveType string, year int) (Quota, error) {
	key := quotaKey{strings.TrimSpace(employeeID), strings.TrimSpace(leaveType), year}
	s.mu.RLock()
	defer s.mu.RUnlock()
	quota, ok := s.quotas[key]
	if !ok {
		return Quota{}, domainError("not_found", "额度不存在")
	}
	return *quota, nil
}

func (s *Service) SubmitRequest(id, employeeID, leaveType string, days []LeaveDay) (LeaveRequest, error) {
	id = strings.TrimSpace(id)
	employeeID = strings.TrimSpace(employeeID)
	leaveType = strings.TrimSpace(leaveType)
	if id == "" || employeeID == "" || leaveType == "" || len(days) == 0 {
		return LeaveRequest{}, domainError("invalid_argument", "申请编号、员工、假种和请假日期不能为空")
	}
	normalized, allocations, fingerprint, err := s.normalizeDays(employeeID, leaveType, days)
	if err != nil {
		return LeaveRequest{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.requests[id]; ok {
		if existing.fingerprint == fingerprint {
			return cloneRequest(existing), nil
		}
		return LeaveRequest{}, domainError("idempotency_conflict", "申请编号已被其他内容使用")
	}
	for year, units := range allocations {
		quota, ok := s.quotas[quotaKey{employeeID, leaveType, year}]
		if !ok {
			return LeaveRequest{}, domainError("not_found", fmt.Sprintf("%d 年额度不存在", year))
		}
		if quota.Closed {
			return LeaveRequest{}, domainError("conflict", fmt.Sprintf("%d 年额度已经关闭", year))
		}
		if quota.AvailableUnits() < units {
			return LeaveRequest{}, domainError("insufficient_quota", fmt.Sprintf("%d 年可用额度不足", year))
		}
	}
	for year, units := range allocations {
		s.quotas[quotaKey{employeeID, leaveType, year}].ReservedUnits += units
	}
	request := &LeaveRequest{
		ID:          id,
		EmployeeID:  employeeID,
		LeaveType:   leaveType,
		Days:        normalized,
		Allocations: allocations,
		TotalUnits:  sumAllocations(allocations),
		Status:      RequestPending,
		CreatedAt:   s.now().UTC(),
		fingerprint: fingerprint,
	}
	s.requests[id] = request
	return cloneRequest(request), nil
}

func (s *Service) ApproveRequest(id string) (LeaveRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	request, ok := s.requests[strings.TrimSpace(id)]
	if !ok {
		return LeaveRequest{}, domainError("not_found", "申请不存在")
	}
	if request.Status == RequestApproved {
		return cloneRequest(request), nil
	}
	if request.Status != RequestPending {
		return LeaveRequest{}, domainError("conflict", "只有待审批申请可以批准")
	}
	for year, units := range request.Allocations {
		quota := s.quotas[quotaKey{request.EmployeeID, request.LeaveType, year}]
		quota.ReservedUnits -= units
		quota.UsedUnits += units
	}
	now := s.now().UTC()
	request.Status = RequestApproved
	request.ApprovedAt = &now
	return cloneRequest(request), nil
}

func (s *Service) WithdrawRequest(id string) (LeaveRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	request, ok := s.requests[strings.TrimSpace(id)]
	if !ok {
		return LeaveRequest{}, domainError("not_found", "申请不存在")
	}
	if request.Status == RequestWithdrawn {
		return cloneRequest(request), nil
	}
	if request.Status != RequestPending {
		return LeaveRequest{}, domainError("conflict", "只有待审批申请可以撤回")
	}
	for year, units := range request.Allocations {
		s.quotas[quotaKey{request.EmployeeID, request.LeaveType, year}].ReservedUnits -= units
	}
	now := s.now().UTC()
	request.Status = RequestWithdrawn
	request.WithdrawnAt = &now
	return cloneRequest(request), nil
}

func (s *Service) GetRequest(id string) (LeaveRequest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	request, ok := s.requests[strings.TrimSpace(id)]
	if !ok {
		return LeaveRequest{}, domainError("not_found", "申请不存在")
	}
	return cloneRequest(request), nil
}

func (s *Service) CloseAndCarry(employeeID, leaveType string, fromYear int, maxUnits Units) (Quota, error) {
	if maxUnits < 0 {
		return Quota{}, domainError("invalid_argument", "结转上限不能为负")
	}
	employeeID = strings.TrimSpace(employeeID)
	leaveType = strings.TrimSpace(leaveType)
	if s.now().UTC().Year() <= fromYear {
		return Quota{}, domainError("conflict", "只能结转已经结束的年度")
	}
	sourceKey := quotaKey{employeeID, leaveType, fromYear}
	targetKey := quotaKey{employeeID, leaveType, fromYear + 1}
	s.mu.Lock()
	defer s.mu.Unlock()
	if record, ok := s.carryovers[sourceKey]; ok {
		target := s.quotas[targetKey]
		if target == nil {
			return Quota{}, domainError("not_found", "结转目标年度额度不存在")
		}
		if record.maxUnits != maxUnits {
			return Quota{}, domainError("idempotency_conflict", "该年度已按不同上限结转")
		}
		return *target, nil
	}
	source, sourceOK := s.quotas[sourceKey]
	target, targetOK := s.quotas[targetKey]
	if !sourceOK || !targetOK {
		return Quota{}, domainError("not_found", "结转源年度或目标年度额度不存在")
	}
	if target.Closed {
		return Quota{}, domainError("conflict", "结转目标年度已经关闭")
	}
	if source.ReservedUnits != 0 {
		return Quota{}, domainError("conflict", "存在待审批占用时不能结转")
	}
	remaining := source.AvailableUnits()
	if remaining < 0 {
		remaining = 0
	}
	carried := remaining
	if carried > maxUnits {
		carried = maxUnits
	}
	source.Closed = true
	target.CarriedUnits += carried
	s.carryovers[sourceKey] = carryoverRecord{maxUnits: maxUnits, carriedUnits: carried}
	return *target, nil
}

func (s *Service) normalizeDays(employeeID, leaveType string, days []LeaveDay) ([]LeaveDay, map[int]Units, string, error) {
	normalized := append([]LeaveDay(nil), days...)
	sort.Slice(normalized, func(i, j int) bool {
		if normalized[i].Date == normalized[j].Date {
			return normalized[i].Part < normalized[j].Part
		}
		return normalized[i].Date < normalized[j].Date
	})
	allocations := make(map[int]Units)
	seen := make(map[string]struct{}, len(normalized))
	parts := make([]string, 0, len(normalized)+2)
	parts = append(parts, employeeID, leaveType)
	requestYear := 0
	for _, item := range normalized {
		day, err := time.Parse("2006-01-02", item.Date)
		if err != nil {
			return nil, nil, "", domainError("invalid_argument", "日期必须使用 YYYY-MM-DD")
		}
		if _, ok := seen[item.Date]; ok {
			return nil, nil, "", domainError("invalid_argument", "同一天不能重复填写")
		}
		seen[item.Date] = struct{}{}
		if !s.calendar.IsWorkday(day) {
			return nil, nil, "", domainError("invalid_argument", fmt.Sprintf("%s 不是工作日", item.Date))
		}
		var units Units
		switch item.Part {
		case FullDay:
			units = 2
		case Morning, Afternoon:
			units = 1
		default:
			return nil, nil, "", domainError("invalid_argument", "请假时段必须是 full、am 或 pm")
		}
		if requestYear == 0 {
			requestYear = day.Year()
		}
		allocations[requestYear] += units
		parts = append(parts, item.Date+":"+string(item.Part))
	}
	return normalized, allocations, strings.Join(parts, "|"), nil
}

func cloneRequest(request *LeaveRequest) LeaveRequest {
	clone := *request
	clone.Days = append([]LeaveDay(nil), request.Days...)
	clone.Allocations = make(map[int]Units, len(request.Allocations))
	for year, units := range request.Allocations {
		clone.Allocations[year] = units
	}
	return clone
}

func sumAllocations(allocations map[int]Units) Units {
	var total Units
	for _, units := range allocations {
		total += units
	}
	return total
}

func domainError(code, message string) error { return &Error{Code: code, Msg: message} }

func dateKey(day time.Time) string { return day.Format("2006-01-02") }
