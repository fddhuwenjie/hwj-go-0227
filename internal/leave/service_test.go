package leave

import (
	"sync"
	"testing"
	"time"
)

func fixedClock(value string) Clock {
	t := mustDate(value)
	return func() time.Time { return t }
}

func mustDate(value string) time.Time {
	t, err := time.Parse("2006-01-02", value)
	if err != nil {
		panic(err)
	}
	return t
}

func TestMonthlyAccrualIsCappedAndIdempotent(t *testing.T) {
	svc := NewService(nil, fixedClock("2031-12-31"))
	_, err := svc.ConfigureQuota(QuotaConfig{"e1", "annual", 2031, 24, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	quota, err := svc.AccrueThrough("e1", "annual", 2031, 12)
	if err != nil {
		t.Fatal(err)
	}
	if quota.EarnedUnits != 24 || quota.AccruedThrough != 12 {
		t.Fatalf("unexpected quota: %+v", quota)
	}
	quota, err = svc.AccrueThrough("e1", "annual", 2031, 6)
	if err != nil || quota.EarnedUnits != 24 || quota.AccruedThrough != 12 {
		t.Fatalf("replay changed quota: %+v, %v", quota, err)
	}
}

func TestMonthlyAccrualRejectsFutureMonth(t *testing.T) {
	svc := NewService(nil, fixedClock("2031-02-15"))
	_, _ = svc.ConfigureQuota(QuotaConfig{"e1", "annual", 2031, 24, 2, 3})
	if _, err := svc.AccrueThrough("e1", "annual", 2031, 3); !IsCode(err, "conflict") {
		t.Fatalf("expected future-month rejection, got %v", err)
	}
	quota, _ := svc.GetQuota("e1", "annual", 2031)
	if quota.EarnedUnits != 2 || quota.AccruedThrough != 0 {
		t.Fatalf("future accrual changed quota: %+v", quota)
	}
}

func TestHalfDaysAndInjectedCalendar(t *testing.T) {
	saturday := mustDate("2031-01-04")
	calendar := NewWorkCalendar([]time.Time{mustDate("2031-01-06")}, []time.Time{saturday})
	svc := NewService(calendar, fixedClock("2031-01-01"))
	_, _ = svc.ConfigureQuota(QuotaConfig{"e1", "annual", 2031, 10, 10, 0})
	request, err := svc.SubmitRequest("r1", "e1", "annual", []LeaveDay{{"2031-01-04", Morning}, {"2031-01-07", Afternoon}})
	if err != nil {
		t.Fatal(err)
	}
	if request.TotalUnits != 2 || request.Allocations[2031] != 2 {
		t.Fatalf("unexpected request: %+v", request)
	}
	if _, err := svc.SubmitRequest("r2", "e1", "annual", []LeaveDay{{"2031-01-06", FullDay}}); !IsCode(err, "invalid_argument") {
		t.Fatalf("expected holiday rejection, got %v", err)
	}
}

func TestCrossYearRequestReservesAtomically(t *testing.T) {
	calendar := NewWorkCalendar(nil, []time.Time{mustDate("2031-12-31"), mustDate("2032-01-01")})
	svc := NewService(calendar, fixedClock("2031-12-01"))
	_, _ = svc.ConfigureQuota(QuotaConfig{"e1", "annual", 2031, 2, 2, 0})
	_, _ = svc.ConfigureQuota(QuotaConfig{"e1", "annual", 2032, 1, 1, 0})
	_, err := svc.SubmitRequest("r1", "e1", "annual", []LeaveDay{{"2031-12-31", FullDay}, {"2032-01-01", FullDay}})
	if !IsCode(err, "insufficient_quota") {
		t.Fatalf("expected insufficient quota, got %v", err)
	}
	quota, _ := svc.GetQuota("e1", "annual", 2031)
	if quota.ReservedUnits != 0 {
		t.Fatalf("partial reservation remained: %+v", quota)
	}
}

func TestApproveAndWithdrawTransitions(t *testing.T) {
	svc := NewService(nil, fixedClock("2031-01-01"))
	_, _ = svc.ConfigureQuota(QuotaConfig{"e1", "annual", 2031, 8, 8, 0})
	_, err := svc.SubmitRequest("approve", "e1", "annual", []LeaveDay{{"2031-01-02", FullDay}})
	if err != nil {
		t.Fatal(err)
	}
	approved, err := svc.ApproveRequest("approve")
	if err != nil || approved.Status != RequestApproved {
		t.Fatalf("approval failed: %+v %v", approved, err)
	}
	quota, _ := svc.GetQuota("e1", "annual", 2031)
	if quota.ReservedUnits != 0 || quota.UsedUnits != 2 {
		t.Fatalf("unexpected approved quota: %+v", quota)
	}
	_, _ = svc.SubmitRequest("withdraw", "e1", "annual", []LeaveDay{{"2031-01-03", Morning}})
	withdrawn, err := svc.WithdrawRequest("withdraw")
	if err != nil || withdrawn.Status != RequestWithdrawn {
		t.Fatalf("withdraw failed: %+v %v", withdrawn, err)
	}
	quota, _ = svc.GetQuota("e1", "annual", 2031)
	if quota.ReservedUnits != 0 || quota.UsedUnits != 2 {
		t.Fatalf("withdraw did not release reservation: %+v", quota)
	}
}

func TestConcurrentRequestsCannotOverspend(t *testing.T) {
	svc := NewService(nil, fixedClock("2031-01-01"))
	_, _ = svc.ConfigureQuota(QuotaConfig{"e1", "annual", 2031, 2, 2, 0})
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i, date := range []string{"2031-01-02", "2031-01-03"} {
		wg.Add(1)
		go func(id, day string) {
			defer wg.Done()
			<-start
			_, err := svc.SubmitRequest(id, "e1", "annual", []LeaveDay{{day, FullDay}})
			results <- err
		}(string(rune('a'+i)), date)
	}
	close(start)
	wg.Wait()
	close(results)
	var succeeded, rejected int
	for err := range results {
		if err == nil {
			succeeded++
		} else if IsCode(err, "insufficient_quota") {
			rejected++
		} else {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if succeeded != 1 || rejected != 1 {
		t.Fatalf("got succeeded=%d rejected=%d", succeeded, rejected)
	}
}

func TestCarryOverClosesSourceAndIsIdempotent(t *testing.T) {
	svc := NewService(nil, fixedClock("2032-01-02"))
	_, _ = svc.ConfigureQuota(QuotaConfig{"e1", "annual", 2031, 10, 10, 0})
	_, _ = svc.ConfigureQuota(QuotaConfig{"e1", "annual", 2032, 10, 2, 1})
	target, err := svc.CloseAndCarry("e1", "annual", 2031, 4)
	if err != nil || target.CarriedUnits != 4 {
		t.Fatalf("carry failed: %+v %v", target, err)
	}
	target, err = svc.CloseAndCarry("e1", "annual", 2031, 4)
	if err != nil || target.CarriedUnits != 4 {
		t.Fatalf("carry replay changed target: %+v %v", target, err)
	}
	if _, err := svc.CloseAndCarry("e1", "annual", 2031, 5); !IsCode(err, "idempotency_conflict") {
		t.Fatalf("expected changed carry limit conflict, got %v", err)
	}
	if _, err := svc.SubmitRequest("old", "e1", "annual", []LeaveDay{{"2031-01-02", Morning}}); !IsCode(err, "conflict") {
		t.Fatalf("expected closed-year rejection, got %v", err)
	}
}
