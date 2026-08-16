package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/huwenjie/hwj-go-0227/internal/leave"
)

type Handler struct {
	service *leave.Service
}

func New(service *leave.Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/healthz":
		h.health(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/quotas":
		h.configureQuota(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/accruals":
		h.accrue(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/requests":
		h.submitRequest(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/carryovers":
		h.carryOver(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/quotas/"):
		h.getQuota(w, r)
	case strings.HasPrefix(r.URL.Path, "/v1/requests/"):
		h.requestAction(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) configureQuota(w http.ResponseWriter, r *http.Request) {
	var input leave.QuotaConfig
	if !decodeJSON(w, r, &input) {
		return
	}
	quota, err := h.service.ConfigureQuota(input)
	writeResult(w, quota, err, http.StatusCreated)
}

func (h *Handler) accrue(w http.ResponseWriter, r *http.Request) {
	var input struct {
		EmployeeID string `json:"employee_id"`
		LeaveType  string `json:"leave_type"`
		Year       int    `json:"year"`
		Month      int    `json:"month"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	quota, err := h.service.AccrueThrough(input.EmployeeID, input.LeaveType, input.Year, input.Month)
	writeResult(w, quota, err, http.StatusOK)
}

func (h *Handler) getQuota(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/quotas/"), "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" {
		http.NotFound(w, r)
		return
	}
	year, err := strconv.Atoi(parts[2])
	if err != nil {
		writeError(w, leaveError("invalid_argument", "年份必须是整数"))
		return
	}
	quota, err := h.service.GetQuota(parts[0], parts[1], year)
	writeResult(w, quota, err, http.StatusOK)
}

func (h *Handler) submitRequest(w http.ResponseWriter, r *http.Request) {
	var input struct {
		ID         string           `json:"id"`
		EmployeeID string           `json:"employee_id"`
		LeaveType  string           `json:"leave_type"`
		Days       []leave.LeaveDay `json:"days"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	request, err := h.service.SubmitRequest(input.ID, input.EmployeeID, input.LeaveType, input.Days)
	writeResult(w, request, err, http.StatusCreated)
}

func (h *Handler) requestAction(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/requests/"), "/")
	if len(parts) == 1 && parts[0] != "" && r.Method == http.MethodGet {
		request, err := h.service.GetRequest(parts[0])
		writeResult(w, request, err, http.StatusOK)
		return
	}
	if len(parts) == 2 && parts[0] != "" && r.Method == http.MethodPost {
		var request leave.LeaveRequest
		var err error
		switch parts[1] {
		case "approve":
			request, err = h.service.ApproveRequest(parts[0])
		case "withdraw":
			request, err = h.service.WithdrawRequest(parts[0])
		default:
			http.NotFound(w, r)
			return
		}
		writeResult(w, request, err, http.StatusOK)
		return
	}
	http.NotFound(w, r)
}

func (h *Handler) carryOver(w http.ResponseWriter, r *http.Request) {
	var input struct {
		EmployeeID string      `json:"employee_id"`
		LeaveType  string      `json:"leave_type"`
		FromYear   int         `json:"from_year"`
		MaxUnits   leave.Units `json:"max_units"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	quota, err := h.service.CloseAndCarry(input.EmployeeID, input.LeaveType, input.FromYear, input.MaxUnits)
	writeResult(w, quota, err, http.StatusOK)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		writeError(w, leaveError("invalid_json", "请求 JSON 无效"))
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, leaveError("invalid_json", "请求只能包含一个 JSON 值"))
		return false
	}
	return true
}

func writeResult(w http.ResponseWriter, value any, err error, successStatus int) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, successStatus, value)
}

func writeError(w http.ResponseWriter, err error) {
	var domain *leave.Error
	if !errors.As(err, &domain) {
		domain = &leave.Error{Code: "internal", Msg: "服务内部错误"}
	}
	status := http.StatusBadRequest
	switch domain.Code {
	case "not_found":
		status = http.StatusNotFound
	case "conflict", "idempotency_conflict", "insufficient_quota":
		status = http.StatusConflict
	case "internal":
		status = http.StatusInternalServerError
	}
	writeJSON(w, status, map[string]string{"code": domain.Code, "message": domain.Msg})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func leaveError(code, message string) error {
	return &leave.Error{Code: strings.TrimSpace(code), Msg: fmt.Sprint(message)}
}
