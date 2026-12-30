// Must do the same work as ../../../go/db/orders/route.go.
import { pool } from "../../../../../lib/db";

// Queries with a name are prepared once per connection, as pgx does in Go.
const LATEST = {
  name: "latest",
  text: `
    SELECT o.id, count(*)::int AS items, sum(i.quantity * i.cents)::int AS cents
    FROM (SELECT id FROM orders WHERE customer = $1 ORDER BY id DESC LIMIT 20) o
    JOIN order_items i ON i.order_id = o.id
    GROUP BY o.id
    ORDER BY o.id DESC`,
};
const ADD_ORDER = {
  name: "add-order",
  text: "INSERT INTO orders (customer) VALUES ($1) RETURNING id",
};
const ADD_ITEMS = {
  name: "add-items",
  text: `
    INSERT INTO order_items (order_id, sku, quantity, cents)
    SELECT $1, * FROM unnest($2::text[], $3::int[], $4::int[])`,
};

type NewOrder = {
  customer: number;
  items: { sku: string; quantity: number; cents: number }[];
};

// GET returns the latest 20 orders of one customer.
export async function GET(request: Request) {
  const customer = Number(new URL(request.url).searchParams.get("customer"));
  if (!Number.isInteger(customer) || customer < 1) {
    return Response.json({ error: "customer must be a number from 1" }, { status: 400 });
  }
  try {
    const { rows } = await pool().query({ ...LATEST, values: [customer] });
    return Response.json(rows);
  } catch (error) {
    return failed(error);
  }
}

// POST adds one order and its items.
export async function POST(request: Request) {
  let order: unknown;
  try {
    order = await request.json();
  } catch {
    order = null;
  }
  if (!isNewOrder(order)) {
    return Response.json({ error: "body must be an order with items" }, { status: 400 });
  }
  try {
    return Response.json({ id: await add(order) }, { status: 201 });
  } catch (error) {
    return failed(error);
  }
}

function isNewOrder(body: any): body is NewOrder {
  return (
    Number.isInteger(body?.customer) &&
    body.customer >= 1 &&
    Array.isArray(body.items) &&
    body.items.length > 0
  );
}

async function add({ customer, items }: NewOrder): Promise<number> {
  const client = await pool().connect();
  try {
    await client.query("BEGIN");
    const { rows } = await client.query({ ...ADD_ORDER, values: [customer] });
    const values = [
      rows[0].id,
      items.map((item) => item.sku),
      items.map((item) => item.quantity),
      items.map((item) => item.cents),
    ];
    await client.query({ ...ADD_ITEMS, values });
    await client.query("COMMIT");
    client.release();
    return rows[0].id;
  } catch (error) {
    client.release(true); // closing the connection also undoes the transaction
    throw error;
  }
}

function failed(error: unknown) {
  console.error(error);
  return Response.json({ error: "database error" }, { status: 500 });
}
