package main

import (
	"tarantool-operator/internal/operator/manager"
)

func main() {
	manager.Run(manager.Config{})
}
