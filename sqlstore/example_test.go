package sqlstore_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jeff-99/crunner"
	"github.com/jeff-99/crunner/sqlstore"
	_ "modernc.org/sqlite"
)

// The host opens the database with its own driver and hands it to the store. The store creates its tables
// the first time, so a restarted process finds the progress of its tasks.
func ExampleNewSQLiteStore() {
	dir, _ := os.MkdirTemp("", "crunner-example")
	defer os.RemoveAll(dir)
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "state.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		panic(err)
	}
	defer db.Close()
	ctx := context.Background()

	run := func(label string) {
		store, err := sqlstore.NewSQLiteStore(ctx, db)
		if err != nil {
			panic(err)
		}
		scheduler := crunner.New(crunner.WithStateStore(store))
		_ = scheduler.Start(ctx)
		done := make(chan struct{})
		_ = scheduler.RegisterTask(func(ctx context.Context, inv *crunner.Invocation) error {
			fmt.Println(label, "runs so far:", inv.Stats().Count)
			close(done)
			return nil
		}, crunner.WithIntervalSchedule(50*time.Millisecond), crunner.WithID("report"))
		<-done
		// Stop discards the result of a run that is still being recorded, so wait until it is saved.
		for i := 0; i < 200; i++ {
			if state, found, _ := store.Load(ctx, "report"); found && state.Count >= 1 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		_ = scheduler.Stop(ctx)
	}

	run("first process:")
	run("after restart:")

	// Output:
	// first process: runs so far: 0
	// after restart: runs so far: 1
}
