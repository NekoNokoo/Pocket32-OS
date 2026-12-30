using System.Text.Json;

namespace Pocket32.Studio;

internal static class Language
{
    private static readonly Dictionary<string,string> strings = Read();
    private static Dictionary<string,string> Read()
    {
        try {
            var path = Path.Combine(AppContext.BaseDirectory, "Pocket32.en.json");
            if (new FileInfo(path).Length > 262144) return new();
            using var doc = JsonDocument.Parse(File.ReadAllBytes(path));
            var root = doc.RootElement;
            if (root.GetProperty("version").GetInt32() == 1 && root.GetProperty("locale").GetString() == "en")
                return root.GetProperty("strings").Deserialize<Dictionary<string,string>>() ?? new();
        } catch (Exception) { /* Optional language pack */ }
        return new();
    }

    public static string Text(string key, params object[] args)
    {
        var text = strings.GetValueOrDefault(key) ?? key;
        for (int i = 0; i < args.Length; i++)
            text = text.Replace("{" + i + "}", args[i].ToString());
        return text;
    }
}
