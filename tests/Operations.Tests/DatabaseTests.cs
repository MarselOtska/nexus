using Testcontainers.PostgreSql;
using Npgsql;
using Xunit;
using System.Net;
using System.Net.Http.Headers;

public class DatabaseTests {
    [Fact]
    [Trait("Category","Docker")]
    public async Task IsolatedPostgres(){
        await using var container=new PostgreSqlBuilder("postgres:17-alpine").Build();
        await container.StartAsync();
        var info=new System.Diagnostics.ProcessStartInfo("dotnet"){
            UseShellExecute=false,
            ArgumentList={typeof(Registry).Assembly.Location,"--urls","http://127.0.0.1:15081"}
        };
        info.Environment["DATABASE"]=container.GetConnectionString();
        info.Environment["TOKEN"]=Guid.NewGuid().ToString();
        using var api=System.Diagnostics.Process.Start(info)!;
        try{
            using var client=new HttpClient{BaseAddress=new Uri("http://127.0.0.1:15081")};
            for(var i=0;i<80;i++){
                if(api.HasExited)throw new Exception("API stopped during startup");
                try{if((await client.GetAsync("/health/ready")).IsSuccessStatusCode)break;}
                catch(HttpRequestException){}
                await Task.Delay(250);
            }
            Assert.Equal(HttpStatusCode.Unauthorized,(await client.GetAsync("/api/v1/events")).StatusCode);
            client.DefaultRequestHeaders.Authorization=new AuthenticationHeaderValue("Bearer",info.Environment["TOKEN"]);
            Assert.Contains("factory-001",await client.GetStringAsync("/api/v1/factories"));
            Assert.Contains("telemetry/batches",await client.GetStringAsync("/openapi/v1.json"));
            var maintenance=await client.GetStringAsync("/api/v1/maintenance");
            Assert.Contains("motor-002",maintenance);
            Assert.Contains("Simulated: ",maintenance);
            Assert.Contains("Simulated: ",await client.GetStringAsync("/api/v1/machines/arm-001/maintenance"));
            Assert.Contains("isolation-forest-v1",await client.GetStringAsync("/api/v1/models"));
            var id="demo-001/fixture-0001/1";
            var fixture=$$"""[{"eventId":"{{id}}","schemaVersion":1,"factoryId":"factory-001","streamEpoch":"demo-001","sequenceNumber":1,"correlationId":"cycle-1","timestamp":"2026-12-31T00:00:00Z","machineId":"fixture-0001","temperature":50,"vibration":1,"rpm":900,"powerKw":5,"operatingHours":1,"productionCount":1,"status":"running","fault":false,"synthetic":true}]""";
            var body=(string json)=>new StringContent(json,System.Text.Encoding.UTF8,"application/json");
            var refused=await (await client.PostAsync("/api/v1/telemetry/batches",body(fixture))).Content.ReadAsStringAsync();
            Assert.Contains("\"rejected\":[0]",refused);
            var stored=await (await client.PostAsync("/api/v1/telemetry/batches",body(fixture.Replace("fixture-0001","motor-001")))).Content.ReadAsStringAsync();
            Assert.Contains("\"accepted\":[\"demo-001/motor-001/1\"]",stored);
            await using var conn=new NpgsqlConnection(container.GetConnectionString());
            await conn.OpenAsync();
            await using var q=new NpgsqlCommand("SELECT count(*) FROM checkpoints WHERE stored=1 AND EXISTS(SELECT 1 FROM telemetry WHERE received IS NOT NULL)",conn);
            Assert.Equal(1L,await q.ExecuteScalarAsync());
        }finally{if(!api.HasExited)api.Kill(true);}
    }
}
