// Command desktopcheck runs only the closed-set synthetic diagnostic.
package main

import (
	"github.com/zxy920319/WuMode-Cli/internal/submission/desktophost"
	"os"
)

func main() {
	if len(os.Args) == 3 {
		switch os.Args[1] {
		case "panel", "listen", "sample":
			desktophost.Run(os.Args[1:])
		}
	}
}
