"""Demo tools with fake data. They never touch a real system.

In roadmap step 3 these move behind an MCP server, and the MCP proxy records
each call.
"""

from __future__ import annotations

import random
import time

TICKETS = [
    {"id": "T-77", "customer_id": "C-1042", "subject": "Login error after reset", "priority": "normal"},
    {"id": "T-81", "customer_id": "C-2210", "subject": "Invoice question", "priority": "low"},
]
CUSTOMERS = {
    "C-1042": {"name": "Demo Customer", "plan": "pro", "open_tickets": 2},
    "C-2210": {"name": "Sample Co", "plan": "free", "open_tickets": 1},
}


def search_tickets(query: str) -> dict:
    time.sleep(0.2)
    words = query.lower().split()
    hits = [t for t in TICKETS if any(w in t["subject"].lower() for w in words)]
    return {"results": hits}


def get_customer(customer_id: str) -> dict:
    time.sleep(0.1)
    if random.random() < 0.2:  # flaky on purpose, so the timeline shows errors
        raise TimeoutError("crm-demo timed out after 1.0 s")
    if customer_id not in CUSTOMERS:
        raise KeyError(f"unknown customer {customer_id}")
    return CUSTOMERS[customer_id]


def update_ticket(ticket_id: str, priority: str) -> dict:
    time.sleep(0.1)
    for t in TICKETS:
        if t["id"] == ticket_id:
            t["priority"] = priority
            return {"ok": True, "ticket": t}
    raise KeyError(f"unknown ticket {ticket_id}")


TOOLS = {"search_tickets": search_tickets, "get_customer": get_customer, "update_ticket": update_ticket}
