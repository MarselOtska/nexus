using Xunit;
using System.Text.Json;
public class ContractTests {
    [Theory]
    [InlineData(1,true,"motor-001",true)]
    [InlineData(2,true,"motor-001",false)]
    [InlineData(1,false,"motor-001",false)]
    [InlineData(1,true,"unknown",false)]
    public void SyntheticOnly(int version,bool synthetic,string machine,bool expected){
        var sample=JsonSerializer.SerializeToElement(new {
            schemaVersion=version,synthetic,machineId=machine,sequenceNumber=1,
            factoryId="factory-001",streamEpoch="demo-001",correlationId="cycle-1",
            eventId=$"demo-001/{machine}/1",timestamp=DateTime.UtcNow,
            temperature=62,vibration=1,rpm=500,powerKw=4,productionCount=0,
            operatingHours=1,status="running",fault=false
        });
        Assert.Equal(expected,Contract.Valid(sample));
    }
}
