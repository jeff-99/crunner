// Sample app: five tasks on short interval schedules, each sleeping 1-10s, backed by a SQLite state store.
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	_ "modernc.org/sqlite"

	"github.com/jeff-99/crunner"
	"github.com/jeff-99/crunner/sqlstore"
)

func main() {
	dbPath := flag.String("db", "sample.db", "SQLite database file")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// busy_timeout avoids SQLITE_BUSY when the scheduler and store write concurrently.
	db, err := sql.Open("sqlite", "file:"+*dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	store, err := sqlstore.NewSQLiteStore(ctx, db)
	if err != nil {
		log.Fatal(err)
	}

	scheduler := crunner.New(crunner.WithStateStore(store))
	if err := scheduler.Start(ctx); err != nil {
		log.Fatal(err)
	}

	for i := 1; i <= 5; i++ {
		name := fmt.Sprintf("task-%d", i)
		every := time.Duration(i*5) * time.Second
		err := scheduler.RegisterTask(
			func(ctx context.Context, inv *crunner.Invocation) error {
				d := time.Duration(1+rand.IntN(10)) * time.Second
				log.Printf("%s: start (working %s)", name, d)
				// Annotations are persisted with the invocation record, even when the run fails.
				inv.Annotate("planned_seconds", strconv.Itoa(int(d.Seconds())))
				inv.Annotate("items_processed", strconv.Itoa(rand.IntN(1000)))
				inv.Annotate("score", strconv.FormatFloat(rand.Float64()*100, 'f', 2, 64))
				select {
				case <-time.After(d):
				case <-ctx.Done():
					return ctx.Err()
				}
				log.Printf("%s: done", name)
				return nil
			},
			crunner.WithIntervalSchedule(every),
			crunner.WithID(name),
			crunner.WithMaxDrift(time.Duration(int(every) / 2)),
		)
		if err != nil {
			log.Fatalf("register %s: %v", name, err)
		}
		log.Printf("registered %s every %s", name, every)
	}

	<-ctx.Done()
	log.Println("shutting down")
	stopCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := scheduler.Stop(stopCtx); err != nil {
		log.Printf("stop: %v", err)
	}
}
