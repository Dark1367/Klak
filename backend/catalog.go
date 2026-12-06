package main

import (
	"encoding/json"
	"strings"
)

// Product: товар каталога. Поля совпадают с данными сайта.
type Product struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Category string         `json:"category"`
	Price    int            `json:"price"`
	OldPrice int            `json:"oldPrice,omitempty"`
	Short    string         `json:"short"`
	Stock    map[string]int `json:"stock"`
}

// InStock: есть ли товар хотя бы в одном шоуруме
func (p Product) InStock() bool {
	for _, n := range p.Stock {
		if n > 0 {
			return true
		}
	}
	return false
}

type Catalog struct {
	list []Product
	byID map[string]Product
}

func loadCatalog(data []byte) (*Catalog, error) {
	var list []Product
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	c := &Catalog{list: list, byID: make(map[string]Product, len(list))}
	for _, p := range list {
		c.byID[p.ID] = p
	}
	return c, nil
}

// Filter возвращает товары нужной категории и/или с текстом в названии (е и ё считаем одной буквой)
func (c *Catalog) Filter(category, query string) []Product {
	norm := func(s string) string { return strings.ReplaceAll(strings.ToLower(s), "ё", "е") }
	q := norm(strings.TrimSpace(query))
	out := make([]Product, 0, len(c.list))
	for _, p := range c.list {
		if category != "" && p.Category != category {
			continue
		}
		if q != "" && !strings.Contains(norm(p.Name+" "+p.Short), q) {
			continue
		}
		out = append(out, p)
	}
	return out
}
