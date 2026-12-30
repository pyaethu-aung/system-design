// Must do the same work as ../../../go/db/report/route.go.
import { pool } from "../../../../../lib/db";
import { type Order, report } from "../../../../../lib/orders";

const RECENT = {
  name: "recent",
  text: `
    SELECT o.id, o.customer, i.sku, i.quantity, i.cents
    FROM (SELECT id, customer FROM orders ORDER BY id DESC LIMIT 1000) o
    JOIN order_items i ON i.order_id = o.id
    ORDER BY o.id DESC`,
};

type Row = { id: number; customer: number; sku: string; quantity: number; cents: number };

// GET sums up the latest 1,000 orders per customer.
export async function GET() {
  try {
    const { rows } = await pool().query<Row>(RECENT);
    return Response.json(report(group(rows)));
  } catch (error) {
    console.error(error);
    return Response.json({ error: "database error" }, { status: 500 });
  }
}

// group turns one row per item into one order with a list of items.
function group(rows: Row[]): Order[] {
  const orders: Order[] = [];
  let last = 0;
  for (const { id, customer, sku, quantity, cents } of rows) {
    if (id !== last) {
      orders.push({ id: `order-${id}`, customer: `customer-${customer}`, items: [] });
      last = id;
    }
    orders[orders.length - 1].items.push({ sku, quantity, cents });
  }
  return orders;
}
