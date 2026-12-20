# Benchmarks

How many tasks can one scheduler run? The answer depends mostly on **your state store's latency**, because the
scheduler saves each run's result on its main loop, one at a time. This page shows what one scheduler does
with an in-memory store, what a slow store does to that, and how to measure it for your own setup.

The numbers below are from one machine and are meant to show the shape, not to be promised:

- AMD Ryzen 7 5700G (12 threads), Linux, Go 1.27.4, `go test -bench ... -benchtime=3x`, 20 December 2026
- an in-memory store unless stated, trivial task bodies, no logging, no OpenTelemetry providers

## What is measured

`BenchmarkRoundOfDueTasks` registers N one-time tasks that all become due at the same instant, waits until
they are due, and measures the time until the last one has finished. That is the worst case for the scheduler:
every timer fires together, so every task competes for the main loop at once.

| Tasks due at once | Time until all have run | Per run | Longest a run started after it was due |
|---:|---:|---:|---:|
| 100 | 1.9 ms | 19.6 µs | 2.7 ms |
| 1,000 | 20.0 ms | 19.7 µs | 20 ms |
| 10,000 | 202 ms | 20.2 µs | 203 ms |

The cost is linear: about 20 microseconds of scheduler work per run, which is roughly 50,000 runs per second
on this machine, and about 4.6 KiB and 52 allocations per run (the figures include creating the run's context,
invocation and result). The "longest" column is the last run in the round waiting for the ones before it, so
it grows with the size of the round: with more tasks due at the same instant than the loop can start within
your `MaxDrift`, some runs are skipped, which is what `MaxDrift` is for.

## The state store sets the ceiling

`BenchmarkRoundOfDueTasksWithASlowStore` adds a fixed delay to every `Record` call, as a database would, with
200 tasks due at once:

| Store latency per `Record` | Per run | Throughput |
|---:|---:|---:|
| none (in-memory) | about 20 µs | about 50,000 runs/s |
| 1 ms | 0.88 ms | about 1,100 runs/s |
| 5 ms | 5.2 ms | about 190 runs/s |

Because the results are saved one after another on the loop, a run costs about the store's latency, and the
throughput of the scheduler is about `1 / latency`. This is also why a slow store delays every task, not only
the one being saved.

## What this means for you

- Divide: tasks times runs per second must stay under the throughput above. 10,000 tasks that each run once
  a minute is 167 runs per second: comfortable with an in-memory store, and about the limit with a 5 ms store.
- Keep the store close (same region, a connection pool that is not exhausted), or turn the invocation log
  off (`sqlstore.WithoutInvocationLog`) if you do not need it: the state row is still saved per run, but the
  insert into the log is not.
- Bursts matter more than averages. Tasks that are due at the same instant, such as many `0 * * * *` crons,
  queue behind each other. Spread them out, raise `MaxDrift`, or limit concurrency deliberately.
- Idle tasks are cheap: a waiting task is one timer.

## Run it yourself

```sh
go test -run xxx -bench 'BenchmarkRoundOfDueTasks' -benchtime=3x -benchmem .
```

The benchmark is in `bench_test.go`. To measure your own store, wrap it the way `slowStore` wraps the in-memory
one, or pass it to `benchmarkRound` through `crunner.WithStateStore`.
