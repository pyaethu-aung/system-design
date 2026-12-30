import { isOrders, report } from "../../../../lib/orders";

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
