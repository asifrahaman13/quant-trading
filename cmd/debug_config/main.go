package main

import (
	"fmt"
	"github.com/asifr/go-scalping/internal/config"
)

func main() {
	cfg, err := config.Load("./configs/service_a.yaml")
	if err != nil {
		fmt.Println("Error:", err)
		return
	}
	fmt.Printf("Number of exchanges: %d\n", len(cfg.Exchanges.Exchanges))
	for i, ex := range cfg.Exchanges.Exchanges {
		fmt.Printf("Exchange %d: name=%s, enabled=%v, base_url='%s'\n", i, ex.Name, ex.Enabled, ex.BaseURL)
	}
}
