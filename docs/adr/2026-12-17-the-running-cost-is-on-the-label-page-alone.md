# The running cost is on the Label page alone

Date: 2026-12-17. Status: **accepted**; implemented. Reverses the part of
docs/adr/023 that put the monthly total in the quilt's info sheet, the
About page's Label panel and the Welcome panel.

## Context

docs/adr/023 has a quilt state what it costs to run, and repeated the
monthly total in three summaries of the Label: the sheet behind the info
button on the quilt and map, the panel on the About page, and the panel
beside signup. Each showed one line under the quilt's name, "About
$11.00/month to keep running".

A person trying Patchwork read that line as the price of a subscription.
A figure per month under a product's name is the shape of a price, and
the summaries have no room for the list of services that shows it is an
expense.

## Decision

1. The monthly total is shown on the Label page and nowhere else in the
   app. The info sheet, the About panel and the Welcome panel name the
   stewards and link to the Label.
2. On the Label page the total sits under the itemized services and says
   who bears it: "The people who run this quilt pay about $11.00 a month
   in all".
3. `GET /api/v1/label` and the instance summary still carry
   `total_monthly_minor`. Nothing changes for a client or a registry.

## Considered

Rewording the line in the summaries ("Running it costs them about $11.00
a month") was built and set aside by the maintainer in favour of removing
it.
