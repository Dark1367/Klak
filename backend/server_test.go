package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func testServer(t *testing.T) http.Handler {
	t.Helper()
	catalog, err := loadCatalog(productsJSON)
	if err != nil {
		t.Fatal(err)
	}
	s := newServer(catalog, t.TempDir())
	s.now = func() time.Time { return time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC) }
	return s.routes()
}

func do(t *testing.T, h http.Handler, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, url, &buf))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func validOrder() OrderRequest {
	return OrderRequest{
		Name: "Илья", Phone: "+7 999 123-45-67", Email: "ilya@example.ru",
		Delivery: "courier", Date: "2026-12-02", Address: "Москва, ул. Покровка, 17",
		Items: []OrderItem{{ID: "klak-75-pro", Qty: 1, Price: 1}, {ID: "lime-linear", Qty: 2}},
	}
}

func TestMain(m *testing.M) {
	if _, err := os.Stat("products.json"); err != nil {
		panic("нет products.json: сначала запустите python3 build.py site")
	}
	os.Exit(m.Run())
}

func TestHealth(t *testing.T) {
	code, body := do(t, testServer(t), "GET", "/api/health", nil)
	if code != 200 || body["status"] != "ok" {
		t.Fatalf("health: %d %v", code, body)
	}
}

func TestProducts(t *testing.T) {
	h := testServer(t)
	if code, body := do(t, h, "GET", "/api/products", nil); code != 200 || body["count"].(float64) != 12 {
		t.Fatalf("каталог: %d %v", code, body["count"])
	}
	if _, body := do(t, h, "GET", "/api/products?category=switches", nil); body["count"].(float64) != 3 {
		t.Fatalf("свитчей должно быть 3, а не %v", body["count"])
	}
	if _, body := do(t, h, "GET", "/api/products?q=лайм", nil); body["count"].(float64) < 1 {
		t.Fatal("поиск по названию ничего не нашёл")
	}
	if code, _ := do(t, h, "GET", "/api/products/klak-75-pro", nil); code != 200 {
		t.Fatal("товар klak-75-pro не найден")
	}
	if code, _ := do(t, h, "GET", "/api/products/nope", nil); code != 404 {
		t.Fatal("для несуществующего товара нужен 404")
	}
}

func TestCreateOrder(t *testing.T) {
	h := testServer(t)
	code, body := do(t, h, "POST", "/api/orders", validOrder())
	if code != 201 {
		t.Fatalf("заказ не создан: %d %v", code, body)
	}
	// цена из браузера (1 ₽) игнорируется: 12 900 + 2 × 2 490 + курьер 390
	if body["total"].(float64) != 12900+2*2490+390 || body["number"] != "K-000001" {
		t.Fatalf("неверный расчёт: %v", body)
	}
	if code, got := do(t, h, "GET", "/api/orders/K-000001", nil); code != 200 || got["customer"] != "Илья" {
		t.Fatalf("заказ не сохранился: %d %v", code, got)
	}
}

func TestPromo(t *testing.T) {
	h := testServer(t)
	o := validOrder()
	o.Promo = "klak10"
	_, body := do(t, h, "POST", "/api/orders", o)
	if body["discount"].(float64) != (12900+4980)/10 {
		t.Fatalf("KLAK10 посчитан неверно: %v", body["discount"])
	}
	o.Promo = "WRONG"
	if code, _ := do(t, h, "POST", "/api/orders", o); code != 422 {
		t.Fatal("неверный промокод должен давать 422")
	}
}

func TestValidation(t *testing.T) {
	h := testServer(t)
	bad := validOrder()
	bad.Name, bad.Phone, bad.Date, bad.Items = "И", "123", "2026-11-30", []OrderItem{{ID: "nope", Qty: 1}}
	code, body := do(t, h, "POST", "/api/orders", bad)
	fields, _ := body["fields"].(map[string]any)
	for _, f := range []string{"name", "phone", "date", "items"} {
		if fields[f] == nil {
			t.Errorf("нет ошибки для поля %s: %v", f, fields)
		}
	}
	if code != 422 {
		t.Fatalf("ожидали 422, получили %d", code)
	}
	pickup := validOrder()
	pickup.Delivery, pickup.Date, pickup.Address = "pickup", "", ""
	if code, body := do(t, h, "POST", "/api/orders", pickup); code != 422 || body["fields"].(map[string]any)["showroom"] == nil {
		t.Fatal("самовывоз без шоурума должен давать ошибку showroom")
	}
	pickup.Showroom = "sokol"
	if code, body := do(t, h, "POST", "/api/orders", pickup); code != 201 || body["shipping"].(float64) != 0 {
		t.Fatalf("самовывоз без даты и адреса должен проходить: %d %v", code, body)
	}
}

func TestBadRequests(t *testing.T) {
	h := testServer(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/orders", bytes.NewBufferString("{не json")))
	if rec.Code != 400 {
		t.Fatalf("битый JSON: %d", rec.Code)
	}
	if code, _ := do(t, h, "GET", "/api/unknown", nil); code != 404 {
		t.Fatal("неизвестный адрес API должен давать 404")
	}
	if code, _ := do(t, h, "DELETE", "/api/orders", nil); code != 405 && code != 404 {
		t.Fatalf("DELETE не должен работать: %d", code)
	}
}
