// Must do the same work as internal/orders/orders.go and the Go routes that use it.

type Order = {
  id: string;
  customer: string;
  items: { sku: string; quantity: number; cents: number }[];
};

type Customer = { customer: string; orders: number; cents: number };

const TOP = 10;

export async function POST(request: Request) {
  let orders: unknown;
  try {
    orders = await request.json();
  } catch {
    orders = null;
  }
  if (!isOrders(orders)) {
    return Response.json({ error: "body must be a list of orders" }, { status: 400 });
  }
  return Response.json(report(orders));
}

function isOrders(body: unknown): body is Order[] {
  return Array.isArray(body) && body.every((order) => Array.isArray(order?.items));
}

function report(orders: Order[]) {
  const byCustomer = new Map<string, Customer>();
  const totals: number[] = [];
  let revenue = 0;

  for (const order of orders) {
    let cents = 0;
    for (const item of order.items) cents += item.quantity * item.cents;
    totals.push(cents);
    revenue += cents;

    let customer = byCustomer.get(order.customer);
    if (!customer) {
      customer = { customer: order.customer, orders: 0, cents: 0 };
      byCustomer.set(order.customer, customer);
    }
    customer.orders++;
    customer.cents += cents;
  }

  totals.sort((a, b) => a - b);
  const customers = [...byCustomer.values()].sort(
    (a, b) => b.cents - a.cents || (a.customer < b.customer ? -1 : 1),
  );

  return {
    orders: orders.length,
    customers: customers.length,
    revenue,
    p50: percentile(totals, 50),
    p95: percentile(totals, 95),
    p99: percentile(totals, 99),
    top: customers.slice(0, TOP),
  };
}

function percentile(sorted: number[], p: number): number {
  if (sorted.length === 0) return 0;
  return sorted[Math.floor(((sorted.length - 1) * p) / 100)];
}
