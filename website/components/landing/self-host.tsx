export function SelfHost() {
  return (
    <section className="sec wrap self-host" aria-labelledby="h-host">
      <div>
        <h2 id="h-host">
          One Go binary,
          <br />
          nothing metered
        </h2>
        <p>You run Writ, back it up, and upgrade it.</p>
      </div>
      <div className="facts">
        <div>
          <h3>Apache 2.0</h3>
          <p>Use and change the source.</p>
        </div>
        <div>
          <h3>On your server</h3>
          <p>Postgres for your team. SQLite for a local trial.</p>
        </div>
      </div>
    </section>
  );
}
