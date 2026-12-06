package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"
)

type server struct {
	catalog *Catalog
	orders  *OrderStore
	site    string
	now     func() time.Time
}

func newServer(catalog *Catalog, site string) *server {
	return &server{catalog: catalog, orders: newOrderStore(), site: site, now: time.Now}
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/products", s.listProducts)
	mux.HandleFunc("GET /api/products/{id}", s.getProduct)
	mux.HandleFunc("POST /api/orders", s.createOrder)
	mux.HandleFunc("GET /api/orders/{number}", s.getOrder)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "Такого адреса API нет")
	})
	mux.Handle("/", http.FileServer(http.Dir(s.site))) // HTML, CSS, JS и картинки сайта
	return logRequests(allowCORS(mux))
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "time": s.now().Format(time.RFC3339)})
}

// GET /api/products?category=switches&q=lime
func (s *server) listProducts(w http.ResponseWriter, r *http.Request) {
	list := s.catalog.Filter(r.URL.Query().Get("category"), r.URL.Query().Get("q"))
	writeJSON(w, http.StatusOK, map[string]any{"count": len(list), "items": list})
}

func (s *server) getProduct(w http.ResponseWriter, r *http.Request) {
	p, ok := s.catalog.byID[r.PathValue("id")]
	if !ok {
		writeError(w, http.StatusNotFound, "Товар не найден")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"product": p, "inStock": p.InStock()})
}

func (s *server) createOrder(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10) // заказ больше 64 КБ не принимаем
	var req OrderRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "Слишком большой запрос")
			return
		}
		writeError(w, http.StatusBadRequest, "Неверный JSON: "+err.Error())
		return
	}
	order, errs := req.Validate(s.catalog, s.now())
	if len(errs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "Проверьте поля заказа", "fields": errs})
		return
	}
	order = s.orders.Add(order, s.now())
	log.Printf("новый заказ %s: %s, %d ₽", order.Number, order.Customer, order.Total)
	w.Header().Set("Location", "/api/orders/"+order.Number)
	writeJSON(w, http.StatusCreated, order)
}

func (s *server) getOrder(w http.ResponseWriter, r *http.Request) {
	o, ok := s.orders.Get(r.PathValue("number"))
	if !ok {
		writeError(w, http.StatusNotFound, "Заказ не найден")
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// ---------- вспомогательное ----------

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// CORS: чтобы сайт, открытый с другого адреса (например, Live Server), мог обращаться к API
func allowCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// в консоль пишем метод, адрес, код ответа и время обработки
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Microsecond))
	})
}
