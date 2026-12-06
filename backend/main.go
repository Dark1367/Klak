// Минимальный бэкенд магазина KLAK: отдаёт сайт, каталог товаров и принимает заказы.
// Запуск из папки backend: go run .   (сайт: http://localhost:8080)
package main

import (
	_ "embed"
	"flag"
	"log"
	"net/http"
)

// products.json собирает build.py из data.py, поэтому цены на сервере и на сайте всегда одинаковые
//
//go:embed products.json
var productsJSON []byte

func main() {
	addr := flag.String("addr", ":8080", "адрес и порт сервера")
	site := flag.String("site", "..", "папка с HTML/CSS/JS сайта")
	flag.Parse()

	catalog, err := loadCatalog(productsJSON)
	if err != nil {
		log.Fatalf("не удалось прочитать каталог: %v", err)
	}
	srv := newServer(catalog, *site)
	log.Printf("KLAK backend запущен: http://localhost%s (товаров: %d)", *addr, len(catalog.list))
	log.Fatal(http.ListenAndServe(*addr, srv.routes()))
}
