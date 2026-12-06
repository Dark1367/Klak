package main

import (
	"fmt"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode"
)

// OrderItem: позиция из корзины. Для товаров каталога цену берём с сервера, а не от браузера.
type OrderItem struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Qty   int    `json:"qty"`
	Price int    `json:"price"`
}

// OrderRequest: то, что присылает форма order.html
type OrderRequest struct {
	Name     string      `json:"name"`
	Phone    string      `json:"phone"`
	Email    string      `json:"email"`
	Delivery string      `json:"delivery"`
	Date     string      `json:"date"`
	Address  string      `json:"address"`
	Point    string      `json:"point"`
	Showroom string      `json:"showroom"`
	Comment  string      `json:"comment"`
	Promo    string      `json:"promo"`
	Items    []OrderItem `json:"items"`
}

type Order struct {
	Number    string      `json:"number"`
	CreatedAt time.Time   `json:"createdAt"`
	Status    string      `json:"status"`
	Customer  string      `json:"customer"`
	Delivery  string      `json:"delivery"`
	Items     []OrderItem `json:"items"`
	Subtotal  int         `json:"subtotal"`
	Discount  int         `json:"discount"`
	Promo     string      `json:"promo,omitempty"`
	Shipping  int         `json:"shipping"`
	Total     int         `json:"total"`
}

var deliveryCost = map[string]int{"courier": 390, "pickup": 0, "point": 290}
var showrooms = map[string]bool{"pokrovka": true, "sokol": true}

// те же промокоды, что и в корзине на сайте
func promoDiscount(code string, items []OrderItem, catalog *Catalog, subtotal int) (int, string) {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "":
		return 0, ""
	case "KLAK10":
		return subtotal * 10 / 100, ""
	case "SWITCH15":
		sum := 0
		for _, it := range items {
			if p, ok := catalog.byID[it.ID]; ok && p.Category == "switches" {
				sum += it.Price * it.Qty
			}
		}
		if sum == 0 {
			return 0, "код действует только на свитчи"
		}
		return sum * 15 / 100, ""
	case "CLICK1000":
		if subtotal < 10000 {
			return 0, "код действует от 10 000 ₽"
		}
		return 1000, ""
	}
	return 0, "такого промокода нет"
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Validate проверяет заказ и считает суммы. Ошибки возвращаются по полям, как на сайте.
func (r *OrderRequest) Validate(catalog *Catalog, now time.Time) (Order, map[string]string) {
	errs := map[string]string{}
	name := strings.TrimSpace(r.Name)
	if len([]rune(name)) < 2 {
		errs["name"] = "Введите имя (минимум 2 символа)"
	}
	if d := digits(r.Phone); len(d) != 11 || (d[0] != '7' && d[0] != '8') {
		errs["phone"] = "Телефон в формате +7 999 123-45-67"
	}
	if _, err := mail.ParseAddress(r.Email); err != nil || !strings.Contains(r.Email, ".") {
		errs["email"] = "Некорректный e-mail"
	}
	shipping, ok := deliveryCost[r.Delivery]
	if !ok {
		errs["delivery"] = "Выберите способ получения"
	}
	switch r.Delivery {
	case "courier":
		day, err := time.Parse("2006-01-02", r.Date)
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		if err != nil || !day.After(today) {
			errs["date"] = "Дата доставки должна быть не раньше завтрашнего дня"
		}
		if len([]rune(strings.TrimSpace(r.Address))) < 5 {
			errs["address"] = "Укажите адрес доставки"
		}
	case "point":
		if len([]rune(strings.TrimSpace(r.Point))) < 5 {
			errs["point"] = "Укажите город и адрес пункта выдачи"
		}
	case "pickup":
		if !showrooms[r.Showroom] {
			errs["showroom"] = "Выберите шоурум"
		}
	}

	order := Order{Customer: name, Delivery: r.Delivery, Shipping: shipping, Status: "new"}
	if len(r.Items) == 0 || len(r.Items) > 50 {
		errs["items"] = "В заказе должен быть хотя бы один товар"
	}
	for _, it := range r.Items {
		if it.Qty < 1 || it.Qty > 99 {
			errs["items"] = fmt.Sprintf("Неверное количество у «%s»", it.ID)
			continue
		}
		if p, ok := catalog.byID[it.ID]; ok {
			it.Name, it.Price = p.Name, p.Price // цене из браузера не доверяем
		} else if strings.HasPrefix(it.ID, "custom-build") {
			// сборку из конструктора считает сайт; проверяем только разумные границы
			if it.Price < 5000 || it.Price > 200000 {
				errs["items"] = "Неверная цена сборки"
				continue
			}
		} else {
			errs["items"] = fmt.Sprintf("Товара «%s» нет в каталоге", it.ID)
			continue
		}
		order.Items = append(order.Items, it)
		order.Subtotal += it.Price * it.Qty
	}
	discount, problem := promoDiscount(r.Promo, order.Items, catalog, order.Subtotal)
	if problem != "" {
		errs["promo"] = "Промокод не применён: " + problem
	}
	if discount > 0 {
		order.Discount, order.Promo = discount, strings.ToUpper(strings.TrimSpace(r.Promo))
	}
	order.Total = order.Subtotal - order.Discount + order.Shipping
	return order, errs
}

// OrderStore хранит заказы в памяти. Mutex нужен, потому что запросы обрабатываются параллельно.
type OrderStore struct {
	mu     sync.Mutex
	next   int
	orders map[string]Order
}

func newOrderStore() *OrderStore {
	return &OrderStore{next: 1, orders: map[string]Order{}}
}

func (s *OrderStore) Add(o Order, now time.Time) Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	o.Number = fmt.Sprintf("K-%06d", s.next)
	o.CreatedAt = now
	s.next++
	s.orders[o.Number] = o
	return o
}

func (s *OrderStore) Get(number string) (Order, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[number]
	return o, ok
}
