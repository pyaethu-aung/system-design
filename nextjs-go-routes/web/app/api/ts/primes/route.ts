// Must do the same work as ../../go/primes/route.go.

const MAX_LIMIT = 10_000_000;

export function GET(request: Request) {
  const limit = Number(new URL(request.url).searchParams.get("limit"));
  if (!Number.isInteger(limit) || limit < 1 || limit > MAX_LIMIT) {
    return Response.json({ error: "limit must be 1 to 10000000" }, { status: 400 });
  }
  return Response.json({ limit, primes: countPrimes(limit) });
}

function countPrimes(limit: number): number {
  let count = 0;
  for (let n = 2; n <= limit; n++) {
    if (isPrime(n)) count++;
  }
  return count;
}

function isPrime(n: number): boolean {
  for (let d = 2; d * d <= n; d++) {
    if (n % d === 0) return false;
  }
  return true;
}
