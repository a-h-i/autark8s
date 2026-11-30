# Writing dashboards

Dashboards live in `dashboards/`, one subfolder per area, and reach Grafana through Git Sync ([connect-grafana-to-the-dashboards.md](runbooks/connect-grafana-to-the-dashboards.md)). Each one answers a question.

## A dashboard answers a question

Before building one, ask: who opens this, and what do they want to know when they do? "Does this host have room for another VM?" is a question. "Everything about the hosts" isn't: nobody opens a dashboard to look at everything, so a dashboard that shows it answers nothing.

- **Every dashboard opens with its question and its occasion,** in the dashboard's `description`, which Grafana shows under the title:

  ```
  The question: <what the reader wants to know>
  Opened when: <what makes someone open it>
  ```
- **The panels follow the question.** Start from what answers it, and the layout falls into place. A panel that answers a different question is a sign it belongs on another dashboard, or nowhere.

## Alerts detect, dashboards explain

An alert catches a bad state whether or not anyone is looking. A dashboard catches it only when someone happens to be. So a state that needs action gets an alert, never a panel that someone is meant to notice.

That leaves three occasions to open a dashboard:

- **After an alert:** why did it fire, since when, and what else changed?
- **Before a decision:** capacity, placing a VM, replacing a drive.
- **After a change:** did the upgrade, migration or new server behave?

So there is no "overview" or "health" dashboard, and no panel that repeats which alerts are firing: Alertmanager shows that.

## A panel earns its place

- **Ask what the reader would do differently after reading it.** If the answer is nothing, the panel goes.
- **Every panel has a one-line `description`** of what it shows and where the number comes from.
- **Show a value against what it is judged by:** use against capacity, wear against rated endurance. A bare number leaves the reader to remember the limit.
- **Where an alert covers the same series, draw its threshold,** so the dashboard and the alert agree on what counts as bad.

## The answer comes first

The top of the dashboard answers the question; the detail that explains the answer sits below it. Rows group by the thing being looked at, such as a host or its drives.

## A dashboard has a way in

A runbook, procedure or troubleshooting page that needs the dashboard links to it, with the variables and time range set for the case. An alert reaches it through that page, by its `runbook_url`. A dashboard that no page links to is a candidate for deletion.

## Build it from a real need

Make a dashboard the second time a question is answered by hand in Explore, from the queries that answered it. A question nobody has asked yet gets no dashboard.

## Queries

- **Intervals:** use `$__rate_interval`. Alloy scrapes every 60 seconds, and each Mimir data source says so in `timeInterval` (`kubernetes/apps/base/lgtm/grafana/helmrelease.yaml`).
- **Data sources:** one per tenant, narrowed with a `cluster` or `host` variable.
- **Changes:** they reach Grafana only through a pull request to `main`, including saves made in the UI.
