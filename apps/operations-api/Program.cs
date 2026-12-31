using Microsoft.EntityFrameworkCore;
using OpenTelemetry.Trace;
using OpenTelemetry.Resources;
using System.Diagnostics;
using Npgsql;
using System.Text.Json;
using Microsoft.AspNetCore.SignalR;
using Microsoft.AspNetCore.RateLimiting;
using System.Threading.RateLimiting;

var builder = WebApplication.CreateBuilder(args);
builder.Services.AddSignalR();
builder.Services.AddDbContext<Registry>(o => o.UseNpgsql(builder.Configuration["DATABASE"]));
using var traces = new ActivitySource("Nexus.Operations");
if (builder.Configuration["OTEL_EXPORTER_OTLP_ENDPOINT"] is not null)
    builder.Services.AddOpenTelemetry().ConfigureResource(r => r.AddService("nexus-api"))
        .WithTracing(t => t.AddSource("Nexus.Operations").AddAspNetCoreInstrumentation().AddOtlpExporter());
builder.Services.AddOpenApi();
builder.Services.AddRateLimiter(o =>
{
    o.RejectionStatusCode = 429;
    o.AddFixedWindowLimiter("ingestion", l =>
    {
        l.PermitLimit = 100;
        l.Window = TimeSpan.FromSeconds(1);
    });
});
builder.WebHost.ConfigureKestrel(o => o.Limits.MaxRequestBodySize = 512_000);
var app = builder.Build();
// Only the isolated scale benchmark accepts fixture-0000 style machine IDs.
Contract.Fixtures = app.Configuration["ALLOW_FIXTURES"] == "true";
var token = app.Configuration["TOKEN"] ?? throw new Exception("TOKEN required");
await using var db = NpgsqlDataSource.Create(app.Configuration["DATABASE"]!);
await using (var init = db.CreateCommand("""
    CREATE TABLE IF NOT EXISTS factories ("Id" text PRIMARY KEY, "Synthetic" boolean NOT NULL);
    INSERT INTO factories VALUES ('factory-001',true) ON CONFLICT DO NOTHING;
    CREATE TABLE IF NOT EXISTS maintenance ("Id" bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
      "MachineId" text, "Performed" timestamptz, "Notes" text);
    INSERT INTO maintenance ("MachineId","Performed","Notes")
      SELECT machine, now() - age, 'Simulated: ' || note FROM (VALUES
        ('motor-001', interval '9 days', 'bearing grease and alignment check'),
        ('motor-002', interval '34 days', 'cooling fan replaced'),
        ('motor-002', interval '3 days', 'thermal sensor calibrated'),
        ('motor-003', interval '21 days', 'coupling inspected'),
        ('conveyor-001', interval '12 days', 'belt tension adjusted'),
        ('conveyor-002', interval '16 days', 'roller set replaced'),
        ('arm-001', interval '27 days', 'joint lubrication'),
        ('arm-002', interval '6 days', 'gripper pads replaced'),
        ('compressor-001', interval '18 days', 'intake filter replaced'),
        ('packaging-001', interval '11 days', 'seal bar cleaned'),
        ('cooling-001', interval '24 days', 'coolant level checked')
      ) AS seed(machine, age, note) WHERE NOT EXISTS (SELECT 1 FROM maintenance);
    CREATE TABLE IF NOT EXISTS model_versions (id text PRIMARY KEY, metadata jsonb);
    INSERT INTO model_versions VALUES
      ('rules-v1', '{"method":"rules","dataset":"synthetic reference, seed 42"}'),
      ('rolling-ewma-v1', '{"method":"rolling-ewma","window":60,"span":30,"dataset":"synthetic reference, seed 42"}'),
      ('isolation-forest-v1', '{"method":"isolation-forest","trees":40,"contamination":0.01,"dataset":"synthetic reference, seed 42"}'),
      ('river-v1', '{"method":"river half-space trees","trees":12,"height":6,"window":100,"dataset":"synthetic reference, seed 42"}')
      ON CONFLICT DO NOTHING;
    CREATE TABLE IF NOT EXISTS simulation_runs (epoch text PRIMARY KEY, seed bigint NOT NULL);
    INSERT INTO simulation_runs VALUES ('demo-001',42) ON CONFLICT DO NOTHING;
    CREATE TABLE IF NOT EXISTS telemetry (
      ordinal bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
      id text PRIMARY KEY, machine text NOT NULL, epoch text NOT NULL,
      seq bigint NOT NULL, observed timestamptz NOT NULL, data jsonb NOT NULL,
      UNIQUE(machine,epoch,seq));
    -- Insert time, just before commit. Rows written before this column existed stay null.
    ALTER TABLE telemetry ADD COLUMN IF NOT EXISTS received timestamptz;
    ALTER TABLE telemetry ALTER COLUMN received SET DEFAULT clock_timestamp();
    CREATE OR REPLACE VIEW machine_states AS SELECT DISTINCT ON(machine,epoch) * FROM telemetry ORDER BY machine,epoch,seq DESC;
    CREATE OR REPLACE VIEW anomalies AS SELECT * FROM telemetry WHERE data->>'fault'='true';
    CREATE OR REPLACE VIEW checkpoints AS SELECT machine,epoch,max(seq) high,count(*) stored,max(seq)-count(*) missing FROM telemetry GROUP BY machine,epoch;
    CREATE INDEX IF NOT EXISTS samples ON telemetry(machine,observed DESC);
    """))
    await init.ExecuteNonQueryAsync();

app.UseRateLimiter();
app.Use(async (ctx, next) =>
{
    if (!ctx.Request.Path.StartsWithSegments("/health") &&
        ctx.Request.Headers.Authorization != "Bearer " + token)
    {
        ctx.Response.StatusCode = 401;
        return;
    }
    await next();
});
app.MapOpenApi();
app.MapHub<Feed>("/live");
app.MapGet("/health/live", () => Results.Ok());
app.MapGet("/health/ready", async (CancellationToken ct) =>
{
    await using var q = db.CreateCommand("SELECT 1");
    return await q.ExecuteScalarAsync(ct);
});
app.MapPost("/api/v1/telemetry/batches", async (JsonElement[] batch, IHubContext<Feed> hub, CancellationToken ct) =>
{
    if (batch.Length is < 1 or > 100) return Results.BadRequest();
    using var write = traces.StartActivity("postgres.batch");
    await using var conn = await db.OpenConnectionAsync(ct);
    await using var tx = await conn.BeginTransactionAsync(ct);
    // Serialize the demo writers so committed cursors cannot overtake one another.
    await using (var gate = new NpgsqlCommand("SELECT pg_advisory_xact_lock(421)", conn, tx))
        await gate.ExecuteNonQueryAsync(ct);
    var accepted = new List<string>();
    var rejected = new List<int>();
    int duplicates = 0;
    for (int i = 0; i < batch.Length; i++)
    {
        var e = batch[i];
        if (!Contract.Valid(e)) { rejected.Add(i); continue; }
        var id = e.GetProperty("eventId").GetString()!;
        await using var cmd = new NpgsqlCommand("""
          INSERT INTO telemetry(id,machine,epoch,seq,observed,data)
          VALUES (@id,@machine,@epoch,@seq,@time,@data::jsonb)
          ON CONFLICT DO NOTHING RETURNING id
          """, conn, tx);
        cmd.Parameters.AddWithValue("id", id);
        cmd.Parameters.AddWithValue("machine", e.GetProperty("machineId").GetString()!);
        cmd.Parameters.AddWithValue("epoch", e.GetProperty("streamEpoch").GetString()!);
        cmd.Parameters.AddWithValue("seq", e.GetProperty("sequenceNumber").GetInt64());
        cmd.Parameters.AddWithValue("time", e.GetProperty("timestamp").GetDateTime());
        cmd.Parameters.AddWithValue("data", e.GetRawText());
        if (await cmd.ExecuteScalarAsync(ct) == null)
        {
            cmd.CommandText = "SELECT id FROM telemetry WHERE id=@id AND data=@data::jsonb";
            if (await cmd.ExecuteScalarAsync(ct) == null) { rejected.Add(i); continue; }
            duplicates++;
        }
        accepted.Add(id);
    }
    await tx.CommitAsync(ct);
    app.Logger.LogInformation("Committed {Accepted} events including {Duplicates} repeats", accepted.Count, duplicates);
    write?.Stop();
    using var broadcast = traces.StartActivity("signalr.committed");
    await hub.Clients.All.SendAsync("committed", accepted, ct);
    return Results.Ok(new { accepted, rejected, duplicates });
}).RequireRateLimiting("ingestion");

async Task<IResult> Query(string sql, string machine = "", long cursor = 0, CancellationToken ct = default)
{
    await using var q = db.CreateCommand(sql);
    q.Parameters.AddWithValue("machine", machine);
    q.Parameters.AddWithValue("cursor", cursor);
    await using var reader = await q.ExecuteReaderAsync(ct);
    var rows = new List<JsonElement>();
    while (await reader.ReadAsync(ct)) rows.Add(JsonSerializer.Deserialize<JsonElement>(reader.GetString(0)));
    return Results.Ok(rows);
}
var api = app.MapGroup("/api/v1");
api.MapGet("/factories", (Registry db, CancellationToken ct) => db.Factories.AsNoTracking().ToListAsync(ct));
api.MapGet("/machines/{id}/maintenance", (Registry db, string id, CancellationToken ct) => db.MaintenanceRecords.AsNoTracking().Where(m => m.MachineId == id).OrderByDescending(m => m.Performed).Take(20).ToListAsync(ct));
api.MapGet("/maintenance", (CancellationToken ct) => Query("""
 SELECT jsonb_build_object('machineId',"MachineId",'performed',"Performed",'notes',"Notes")
 FROM maintenance ORDER BY "Performed" DESC LIMIT 200
 """, ct: ct));
api.MapGet("/models", (CancellationToken ct) => Query("SELECT metadata || jsonb_build_object('id',id) FROM model_versions ORDER BY id", ct: ct));
api.MapGet("/machines", (CancellationToken ct) => Query("SELECT DISTINCT ON(machine) data FROM telemetry ORDER BY machine,seq DESC", ct: ct));
api.MapGet("/machines/{id}", (string id, CancellationToken ct) => Query("SELECT data FROM telemetry WHERE machine=@machine ORDER BY seq DESC LIMIT 1", id, ct: ct));
const string history = "SELECT data || jsonb_build_object('cursor',ordinal) FROM telemetry WHERE ordinal>@cursor ";
api.MapGet("/events", (long? cursor, CancellationToken ct) => Query(history + "ORDER BY ordinal LIMIT 100", cursor: cursor ?? 0, ct: ct));
api.MapGet("/machines/{id}/telemetry", (string id, long? cursor, CancellationToken ct) => Query(history + "AND machine=@machine ORDER BY ordinal LIMIT 100", id, cursor ?? 0, ct));
api.MapGet("/machines/{id}/anomalies", (string id, long? cursor, CancellationToken ct) => Query(history + "AND machine=@machine AND data->>'fault'='true' ORDER BY ordinal LIMIT 100", id, cursor ?? 0, ct));
api.MapGet("/synchronization/status", (CancellationToken ct) => Query("""
 SELECT jsonb_build_object('machine',machine,'epoch',epoch,'stored',count(*),'high',max(seq),'missing',max(seq)-count(*))
 FROM telemetry GROUP BY machine,epoch ORDER BY machine
 """, ct: ct));
api.MapGet("/machines/{id}/summary", (string id, int minutes, CancellationToken ct) =>
 minutes is 1 or 5 ? Query($"""
 SELECT jsonb_build_object('time',date_bin(interval '{minutes} minutes',observed,'2000-01-01'::timestamptz),
 'temperature',avg((data->>'temperature')::float),'powerKw',avg((data->>'powerKw')::float),'samples',count(*))
 FROM telemetry WHERE machine=@machine GROUP BY date_bin(interval '{minutes} minutes',observed,'2000-01-01'::timestamptz)
 ORDER BY min(observed) DESC LIMIT 100
 """, id, ct: ct) : Task.FromResult<IResult>(Results.BadRequest()));
await app.RunAsync();
public class Feed : Hub { }
public static class Contract
{
    public static bool Fixtures { get; set; }
    public static bool Valid(JsonElement e)
    {
        try
        {
            string S(string key) => e.GetProperty(key).GetString()!;
            bool Range(string k, double max) => e.GetProperty(k).GetDouble() is var v && v >= 0 && v <= max;
            var n = e.GetProperty("sequenceNumber").GetInt64();
            var m = S("machineId");
            return n > 0 && e.GetProperty("synthetic").GetBoolean() && e.GetProperty("schemaVersion").GetInt32() == 1
                && S("factoryId") == "factory-001" && S("streamEpoch") == "demo-001"
                && (System.Text.RegularExpressions.Regex.IsMatch(m, @"\A(?:(?:arm|conveyor)-00[12]|motor-00[123]|(?:cooling|compressor|packaging)-001)\z")
                    || Fixtures && System.Text.RegularExpressions.Regex.IsMatch(m, @"\Afixture-[0-9]{4}\z"))
                && S("eventId") == $"demo-001/{m}/{n}" && S("correlationId") == $"cycle-{n}"
                && e.GetProperty("timestamp").GetDateTime().Kind == DateTimeKind.Utc
                && Range("temperature", 200) && Range("vibration", 100) && Range("rpm", 20000)
                && Range("powerKw", 1000) && Range("operatingHours", 1e9) && Range("productionCount", 1e15)
                && S("status") == (e.GetProperty("fault").GetBoolean() ? "warning" : "running");
        }
        catch (Exception ex) when (ex is KeyNotFoundException or InvalidOperationException or FormatException or ArgumentException) { return false; }
    }
}
