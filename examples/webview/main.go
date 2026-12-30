package main

import "github.com/onix-engine/onix"

func main() {
	if err := OnixRun(onix.NewApp()); err != nil {
		panic(err)
	}
}
