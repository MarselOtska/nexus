using Microsoft.EntityFrameworkCore;

public class Registry(DbContextOptions<Registry> options) : DbContext(options)
{
    public DbSet<Factory> Factories => Set<Factory>();
    public DbSet<Maintenance> MaintenanceRecords => Set<Maintenance>();
    protected override void OnModelCreating(ModelBuilder b)
    {
        b.Entity<Factory>().ToTable("factories");
        b.Entity<Maintenance>().ToTable("maintenance");
    }
}
public record Factory(string Id, bool Synthetic);
public record Maintenance(long Id, string MachineId, DateTime Performed, string Notes);
