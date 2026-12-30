// The work that the TypeScript routes share. It must do the same as
// ../internal/orders/orders.go.

export type Order = {
  id: string;
  customer: string;
  items: Item[];
};

export type Item = { sku: string; quantity: number; cents: number };

type Customer = { customer: string; orders: number; cents: number };

const TOP = 10;
const MAX_INT = 2 ** 31 - 1; // of an int column in the database

export function isOrders(body: unknown): body is Order[] {
  return (
    Array.isArray(body) &&
    body.every((order) => order?.customer && typeof order.customer === "string" && isItems(order.items))
  );
}

// isItems checks each item, and that the total of the order fits in the int
// columns and sums of the database.
export function isItems(items: any): items is Item[] {
  if (!Array.isArray(items)) return false;
  let total = 0;
  for (const item of items) {
    if (!item?.sku || typeof item.sku !== "string") return false;
    if (!isInt(item.quantity, 1) || !isInt(item.cents, 0)) return false;
    total += item.quantity * item.cents;
    if (total > MAX_INT) return false;
  }
  return true;
}

export function isInt(value: unknown, min: number): value is number {
  return Number.isInteger(value) && (value as number) >= min && (value as number) <= MAX_INT;
}

export function report(orders: Order[]) {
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
