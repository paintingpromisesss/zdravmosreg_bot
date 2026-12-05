package watcher

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
)

func run(ctx context.Context, c config, check bool) error {
	client := newClient()
	if check {
		s, err := fetch(ctx, client, c)
		if err != nil { return err }
		total := 0
		for _, n := range s.Counts { total += n }
		fmt.Printf("API OK; exact slots: %d; available: %d\n",len(s.Counts),total)
		for _, x := range increases(snapshot{},s) { fmt.Printf("%s: %d\n",x.Key,x.After) }
		return nil
	}
	return runMenu(ctx, client, c)
}

// Main runs the read-only watcher or an explicit schedule check.
func Main() {
	check := flag.Bool("check", false, "one read-only check, no notifications or state updates")
	flag.Parse()
	if flag.NArg() != 0 { log.Fatal("unexpected positional arguments") }
	c, err := loadConfig(*check)
	if err != nil { log.Fatal(err) }
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, c, *check); err != nil { log.Fatal(err) }
}
