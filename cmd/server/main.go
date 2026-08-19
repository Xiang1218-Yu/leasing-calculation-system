package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/tog/leasing-calculation-system/internal/domain"
	"github.com/tog/leasing-calculation-system/internal/service"
	"github.com/tog/leasing-calculation-system/internal/store"
)

func main() {
	dataPath := envOr("DATA_PATH", "data/store.json")
	addr := envOr("ADDR", ":8080")

	st, err := store.New(dataPath)
	must(err)

	// 自动种子：库为空时写入示例商品与用户。
	if empty, err := isEmpty(st); err == nil && empty {
		c := service.NewContainer(st, service.SystemClock{}, service.NewIDGen(0))
		_ = c.SeedDemoData()
	}

	c := service.NewContainer(st, service.SystemClock{}, service.NewIDGen(1000))
	srv := newServer(c)
	srv.routes()

	// 启动后台逾期扫描：每天检查所有 active 租赁单。
	go runOverdueScanner(c)

	httpLog("listening on %s, data=%s", addr, dataPath)
	if err := http.ListenAndServe(addr, srv.mux); err != nil {
		fatal("server: %v", err)
	}
}

// server 持有服务容器与路由。
type server struct {
	c    *service.Container
	mux  *http.ServeMux
}

func newServer(c *service.Container) *server {
	return &server{c: c, mux: http.NewServeMux()}
}

func (s *server) routes() {
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /products", s.listProducts)
	s.mux.HandleFunc("POST /products", s.createProduct)
	s.mux.HandleFunc("GET /products/{id}", s.getProduct)
	s.mux.HandleFunc("GET /users", s.listUsers)
	s.mux.HandleFunc("POST /users", s.createUser)
	s.mux.HandleFunc("GET /users/{id}", s.getUser)
	s.mux.HandleFunc("POST /rentals", s.createRental)
	s.mux.HandleFunc("GET /rentals", s.listRentals)
	s.mux.HandleFunc("GET /rentals/{id}", s.getRental)
	s.mux.HandleFunc("POST /rentals/{id}/pay-deposit", s.payDeposit)
	s.mux.HandleFunc("POST /rentals/{id}/return", s.returnRental)
	s.mux.HandleFunc("POST /rentals/{id}/check-overdue", s.checkOverdue)
	s.mux.HandleFunc("POST /admin/scan-overdue", s.scanOverdue)
	s.mux.HandleFunc("GET /fines", s.listFines)
	s.mux.HandleFunc("GET /fines/{id}", s.getFine)
}

// ---- 通用响应 ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func respondStoreErr(w http.ResponseWriter, err error) {
	if err == store.ErrNotFound {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeErr(w, http.StatusBadRequest, err.Error())
}

// ---- health ----

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

// ---- products ----

func (s *server) listProducts(w http.ResponseWriter, r *http.Request) {
	ps, err := s.c.Product.List()
	if err != nil {
		respondStoreErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": ps})
}

func (s *server) createProduct(w http.ResponseWriter, r *http.Request) {
	var in service.CreateProductInput
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	p, dep, err := s.c.Product.Create(in)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 201, map[string]any{"product": p, "deposit_per_item": dep.StringFixed(2), "strategy": domain.DefaultDepositStrategy(p.Type).Name()})
}

func (s *server) getProduct(w http.ResponseWriter, r *http.Request) {
	p, err := s.c.Product.Get(r.PathValue("id"))
	if err != nil {
		respondStoreErr(w, err)
		return
	}
	dep, _ := domain.CalcLineDeposit(p, 1)
	writeJSON(w, 200, map[string]any{"product": p, "deposit_per_item": dep.StringFixed(2), "strategy": domain.DefaultDepositStrategy(p.Type).Name()})
}

// ---- users ----

func (s *server) listUsers(w http.ResponseWriter, r *http.Request) {
	us, err := s.c.User.List()
	if err != nil {
		respondStoreErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": us})
}

func (s *server) createUser(w http.ResponseWriter, r *http.Request) {
	var in service.CreateUserInput
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	u, err := s.c.User.Create(in)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 201, map[string]any{"user": u})
}

func (s *server) getUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.c.User.Get(r.PathValue("id"))
	if err != nil {
		respondStoreErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"user": u})
}

// ---- rentals ----

func (s *server) createRental(w http.ResponseWriter, r *http.Request) {
	var in service.CreateRentalInput
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	rental, err := s.c.Rental.Create(in)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 201, map[string]any{"rental": rental})
}

func (s *server) listRentals(w http.ResponseWriter, r *http.Request) {
	rs, err := s.c.Rental.List()
	if err != nil {
		respondStoreErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": rs})
}

func (s *server) getRental(w http.ResponseWriter, r *http.Request) {
	rental, err := s.c.Rental.Get(r.PathValue("id"))
	if err != nil {
		respondStoreErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"rental": rental})
}

func (s *server) payDeposit(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Amount string `json:"amount"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	rental, err := s.c.Rental.PayDeposit(r.PathValue("id"), in.Amount)
	if err != nil {
		respondStoreErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"rental": rental})
}

func (s *server) returnRental(w http.ResponseWriter, r *http.Request) {
	var in service.ReturnInput
	if err := decodeJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	in.RentalID = r.PathValue("id")
	res, err := s.c.Rental.Return(in)
	if err != nil {
		respondStoreErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"result": res})
}

func (s *server) checkOverdue(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("as_of")
	if q == "" {
		q = domain.FormatDate(s.c.Clock.Now())
	}
	rental, fine, err := s.c.Rental.CheckOverdue(r.PathValue("id"), q)
	if err != nil {
		respondStoreErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"rental": rental, "fine": fine})
}

func (s *server) scanOverdue(w http.ResponseWriter, r *http.Request) {
	asOf := r.URL.Query().Get("as_of")
	if asOf == "" {
		asOf = domain.FormatDate(s.c.Clock.Now())
	}
	report, err := s.c.ScanOverdue(asOf)
	if err != nil {
		respondStoreErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"report": report})
}

// ---- fines ----

func (s *server) listFines(w http.ResponseWriter, r *http.Request) {
	fs, err := s.c.Fine.List()
	if err != nil {
		respondStoreErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": fs})
}

func (s *server) getFine(w http.ResponseWriter, r *http.Request) {
	f, err := s.c.Fine.Get(r.PathValue("id"))
	if err != nil {
		respondStoreErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"fine": f})
}

// ---- helpers ----

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(getenv(key)); v != "" {
		return v
	}
	return def
}

func isEmpty(st *store.JSONFileStore) (bool, error) {
	ps, err := st.List("products")
	if err != nil {
		return false, err
	}
	return len(ps) == 0, nil
}

func must(err error) {
	if err != nil {
		fatal("init: %v", err)
	}
}

// strconv 引用占位（避免 import 未用告警，部分平台需要）。
var _ = time.Second
