# Garage manager

The words used for one mechanic's record of the work he does on his customers' vehicles, and of what he spent and charged for it.

## Language

**Vehicle**:
A motor vehicle the mechanic works on, whether a sedan, a truck or a van. It has a make, a model and a customer.
_Avoid_: Car, auto

**Customer**:
The person a vehicle belongs to, known to the app only as a name on that vehicle. Vehicles with the same name form one group.
_Avoid_: Owner, client, account

**Job**:
One entry of work done on one vehicle on one date. It names the services done and carries one spent amount and one charged amount for the whole entry.
_Avoid_: Visit, work order, ticket

**Odometer**:
The reading the mechanic types on a job. It can be left blank.
_Avoid_: Mileage, miles

**Service**:
A kind of work the mechanic offers, such as an oil change. A job names one or more services, and a renamed service shows its new name on every job that has it.
_Avoid_: Item, task, labor

**Price list**:
The mechanic's services, each with what he charges, what the parts usually cost and an optional reminder.
_Avoid_: Catalog, menu

**Reminder**:
A number of months on a service. Once that long has passed since a vehicle last had the service, the vehicle is due.

**Due**:
The state of a vehicle that is not archived and whose reminder for some service has run out.
_Avoid_: Overdue

**Spent**:
The full amount the mechanic paid for parts on a job, sales tax included. It never includes his time.
_Avoid_: Cost, expenses

**Charged**:
The full amount the mechanic charged the customer for a job, sales tax included.
_Avoid_: Price, revenue, billed

**Profit**:
Charged minus spent, for one job or for a set of jobs.
_Avoid_: Margin, earnings

**Parts receipt**:
A photo or PDF of what the mechanic paid for parts, attached to a job.
_Avoid_: Receipt on its own, attachment

**Printout**:
A document the mechanic prints or saves as a PDF. There are three: the service history, My records and the customer receipt.
_Avoid_: Report

**Service history**:
The printout of a vehicle's jobs with no money on it, for the customer or a buyer.
_Avoid_: Report, customer copy

**My records**:
The printout of a vehicle's jobs with spent, charged and profit, for the mechanic only.
_Avoid_: Report, my copy

**Customer receipt**:
The printout for one job, showing the work done and the amount charged as the total paid.
_Avoid_: Invoice, bill

**Archived vehicle**:
A vehicle the mechanic no longer expects to see. It is hidden from the vehicle list and never shows as due, and its jobs still count in the money totals.
_Avoid_: Deleted vehicle, inactive vehicle
