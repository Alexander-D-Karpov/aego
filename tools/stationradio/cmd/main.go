// Command stationradio builds a separate two-player story project from Signal Station.
package main

import (
	"fmt"
	"os"

	"go.akarpov.ru/aego/tools/stationradio"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./tools/stationradio/cmd NEW_DIRECTORY")
		os.Exit(2)
	}
	if err := stationradio.Create(".", os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
