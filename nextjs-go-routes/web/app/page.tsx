export default function Page() {
  return (
    <main>
      <h1>route.ts and route.go</h1>
      <ul>
        <li>
          <a href="/api/go/hello">/api/go/hello</a>
        </li>
        <li>
          <a href="/api/ts/primes?limit=100000">/api/ts/primes</a>
        </li>
        <li>
          <a href="/api/go/primes?limit=100000">/api/go/primes</a>
        </li>
      </ul>
    </main>
  );
}
