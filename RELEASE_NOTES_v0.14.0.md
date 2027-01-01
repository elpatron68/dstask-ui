### Release Notes – v0.14.0

This release shows how much time you spend on your tasks.

- **Time**
  - "More" → "Time" shows how long your tasks were active, with sums for tasks, projects and days: today, this week, this month or any period. You can download the times as a CSV file.
  - The times come from the history of dstask, from "start" to "stop" or "done". So they also cover the past, and other computers after a sync.
  - The page of a task lists all its times. Lists and the second screen show how long a task has been active.
  - Tasks that were active at the same time all count in full. Tasks completed without "start" have no time.

- **Correct times**
  - If you forgot to stop a task, click "correct" next to the time. You can change start and end, or exclude the time.
  - Times of more than 10 hours are marked, but never changed automatically. Set the limit with `timeWarnHours` in `config.yaml`; 0 switches it off.
  - Corrections are small files in the directory `time` of your task repository, and are synced with your tasks.

- **Update**
  - The notice about a new version now explains how to update.
  - If you use the automatic start, download the new version and run it with `service install`, see the [README](https://github.com/elpatron68/dstask-ui/blob/v0.14.0/README.md#start-automatically). Your settings and tasks stay.
