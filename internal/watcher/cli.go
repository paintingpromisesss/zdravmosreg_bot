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

// Main runs the watcher or an explicit CLI operation.
func Main() {
	check := flag.Bool("check",false,"one read-only check, no notifications or state updates")
	book := flag.String("book","","explicitly book one exact slot: YYYY-MM-DDTHH:MM")
	appointments := flag.Bool("appointments",false,"read-only existing records check")
	authCheck := flag.Bool("auth-check",false,"refresh own session and check existing records; no booking")
	cancelID := flag.String("cancel","","preview cancellation of one exact record ID")
	confirmCancel := flag.Bool("confirm-cancel",false,"actually cancel the record selected by -cancel")
	flag.Parse()
	c,err := loadConfig(*check || *book != "" || *appointments || *authCheck || *cancelID != "")
	if err != nil { log.Fatal(err) }
	ctx,stop := signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM)
	defer stop()
	modes := 0
	for _, enabled := range []bool{*check, *book != "", *appointments, *authCheck, *cancelID != ""} { if enabled { modes++ } }
	if modes > 1 { log.Fatal("choose one of -check, -appointments, -auth-check, -book, -cancel") }
	if *confirmCancel && *cancelID == "" { log.Fatal("-confirm-cancel requires -cancel ID") }
	if *cancelID != "" { if err := manualCancel(ctx,c,*cancelID,*confirmCancel); err != nil { log.Fatal(err) }; return }
	if *authCheck {
		if c.Auth.seed == "" { log.Fatal("PORTAL_REFRESH_TOKEN required for -auth-check") }
		if err := listAppointments(ctx,c); err != nil { log.Fatal(err) }; return
	}
	if *appointments { if err := listAppointments(ctx,c); err != nil { log.Fatal(err) }; return }
	if *book != "" { if err := manualBook(ctx,c,*book); err != nil { log.Fatal(err) }; return }
	if !*check { if err := validateMode(c); err != nil { log.Fatal(err) } }
	if err := run(ctx,c,*check); err != nil { log.Fatal(err) }
}
