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
            await using var conn=new NpgsqlConnection(container.GetConnectionString());
            await conn.OpenAsync();
            await using var q=new NpgsqlCommand("SELECT count(*) FROM checkpoints",conn);
            Assert.Equal(0L,await q.ExecuteScalarAsync());
        }finally{if(!api.HasExited)api.Kill(true);}
    }
}
