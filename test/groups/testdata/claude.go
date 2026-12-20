// A stand-in for Claude Code that only waits, so a check can count how many
// times each conversation was resumed.
package main

import "time"

func main() {
	for {
		time.Sleep(time.Hour)
	}
}
