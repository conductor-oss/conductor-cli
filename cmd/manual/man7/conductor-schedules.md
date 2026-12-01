% CONDUCTOR-SCHEDULES 7 "2026-11-30" "Conductor CLI" "Conductor Manual"

# NAME

conductor-schedules - run workflows on a recurring schedule

# CREATE A SCHEDULE

Available on OSS and Enterprise with the scheduler enabled.
Register the workflow before scheduling it.

Run my_workflow daily at noon UTC:

```
conductor schedule create --name daily_task \
  --cron '0 0 12 * * *' --workflow my_workflow
conductor schedule list
conductor schedule get daily_task
```

Cron expressions have six fields: second, minute, hour, day of month, month,
and day of week. They are not five-field Unix crontab expressions.
The CLI submits a single expression with the server's UTC default.
Use --version to pin the workflow definition; 0 selects the latest version.

# INPUT AND PAUSED CREATION

```
conductor schedule create --name daily_report \
  --cron '0 0 12 * * *' --workflow my_workflow \
  --input '{"report":"daily"}' --paused
conductor schedule resume daily_report
conductor schedule pause daily_report
```

--input must be a JSON object. --paused creates the schedule without starting its
scheduled runs. Pause and resume change the schedule; they do not stop or restart
workflow executions that have already started.

# UPDATE OR DELETE

```
conductor schedule update --name daily_task \
  --cron '0 30 12 * * *' --workflow my_workflow
conductor schedule delete daily_task
```

Create rejects an existing name. Update requires an existing name and submits a
replacement definition, not a partial patch. With flags, provide --name, --cron,
and --workflow together. Include input, version, and paused settings that must be
retained; omitted values use their defaults.

# JSON FILES AND STDIN

For additional settings, save this request as schedule.json:

```
{
  "name": "daily_task",
  "cronExpression": "0 0 12 * * *",
  "paused": false,
  "runCatchupScheduleInstances": false,
  "startWorkflowRequest": {
    "name": "my_workflow",
    "version": 1,
    "input": {"report": "daily"}
  }
}
```

```
conductor schedule create schedule.json
conductor schedule update < schedule.json
```

Use either file/stdin input or the definition flags. Supplying --name, --cron, or
--workflow selects flag mode, which ignores the file and stdin.

scheduleStartTime and scheduleEndTime accept Unix epoch milliseconds.
runCatchupScheduleInstances requests missed occurrences after a scheduling gap;
it is false by default.

The CLI ignores zoneId, cronSchedules, and description in JSON input. Updating a
schedule through the CLI can reset those fields. Use the server UI or API to
manage schedules that need them.

# SEE ALSO

conductor-schedule-create(1), conductor-schedule-update(1), conductor-schedule-get(1),
conductor-schedule-pause(1), conductor-schedule-resume(1), conductor-schedule-delete(1)
