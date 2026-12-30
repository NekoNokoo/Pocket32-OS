using System.Net;
using Pocket32.Studio;

void Check(bool condition, string scenario)
{
    if (!condition)
        throw new Exception(scenario);
}

Check(StudioEndpoint.Parse([]).Port == 47322, "default Bridge port");
var endpoint = StudioEndpoint.Parse(["--port", "61616"]);
Check(endpoint.Studio.AbsoluteUri == "http://127.0.0.1:61616/studio", "loopback Studio route");
string[][] invalidArguments = [["61616"], ["--port"], ["--port", "0"], ["--port", "65536"], ["--port", "+4"], ["--port", " 5"], ["--port", "1", "--port", "2"]];
foreach (var arguments in invalidArguments)
{
    try
    {
        StudioEndpoint.Parse(arguments);
        throw new Exception($"accepted invalid arguments: {string.Join(' ', arguments)}");
    }
    catch (ArgumentException) { }
}

foreach (var route in new[] { "/studio", "/simulator" })
    Check(endpoint.AllowsNavigation($"http://127.0.0.1:61616{route}"), $"allowed route {route}");

string[] blocked = [
    "http://127.0.0.1:61617/studio", "https://127.0.0.1:61616/studio",
    "http://localhost:61616/studio", "http://127.1:61616/studio", "http://[::1]:61616/studio",
    "http://127.0.0.1:61616/other", "http://127.0.0.1:61616/assets/file", "http://127.0.0.1:61616/studio/",
    "http://127.0.0.1:61616/studio?token=abc", "http://user@127.0.0.1:61616/studio",
    "http://127.0.0.1:61616/studio#other", "file:///C:/studio", "data:text/html,<p>test</p>",
    "//127.0.0.1:61616/studio", "../studio",
];
foreach (var destination in blocked)
    Check(!endpoint.AllowsNavigation(destination), $"blocked navigation {destination}");

using var response = new HttpResponseMessage(HttpStatusCode.OK);
Check(!StudioEndpoint.IsBridgePage(response), "a generic loopback response is rejected");
response.Headers.Add("X-Pocket32-UI", "1");
Check(StudioEndpoint.IsBridgePage(response), "current Bridge page is accepted");
response.StatusCode = HttpStatusCode.TemporaryRedirect;
Check(!StudioEndpoint.IsBridgePage(response), "redirect is rejected");
response.StatusCode = HttpStatusCode.OK;
response.Headers.Remove("X-Pocket32-UI");
response.Headers.Add("X-Pocket32-UI", ["1", "2"]);
Check(!StudioEndpoint.IsBridgePage(response), "ambiguous Bridge version is rejected");
foreach (var (reply, expected) in new[] {
    ("HTTP/1.1 200 OK\r\nX-Pocket32-UI: 1", BridgeAvailability.Ready),
    ("HTTP/1.1 200 OK", BridgeAvailability.UnexpectedResponse),
    ("HTTP/1.1 200 OK\r\nX-Pocket32-UI: 2", BridgeAvailability.UnexpectedResponse),
    ("HTTP/1.1 307 Temporary Redirect\r\nLocation: /studio\r\nX-Pocket32-UI: 1", BridgeAvailability.UnexpectedResponse),
    ("", BridgeAvailability.Unavailable),
})
{
    using var listener = new System.Net.Sockets.TcpListener(IPAddress.Loopback, 0);
    listener.Start();
    var local = new StudioEndpoint(((IPEndPoint)listener.LocalEndpoint).Port);
    using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(8));
    var checking = local.WaitForBridgeAsync(timeout.Token);

    using (var connection = await listener.AcceptTcpClientAsync(timeout.Token))
    {
        await using var stream = connection.GetStream();
        using var input = new StreamReader(stream, leaveOpen: true);
        Check(await input.ReadLineAsync(timeout.Token) == "HEAD /studio HTTP/1.1", "native readiness uses HEAD");
        while (!string.IsNullOrEmpty(await input.ReadLineAsync(timeout.Token))) { }
        if (reply.Length != 0)
            await stream.WriteAsync(System.Text.Encoding.ASCII.GetBytes(reply + "\r\nContent-Length: 0\r\n\r\n"), timeout.Token);
        Check(await checking == expected, $"Bridge startup returns {expected} for {reply}");
    }
}

Console.WriteLine("Pocket Studio startup and navigation checks passed");

Check(SetupPolicy.IsPrivate(IPAddress.Parse("192.168.1.1")), "private LAN");
Check(!SetupPolicy.IsPrivate(IPAddress.Loopback) && !SetupPolicy.IsPrivate(IPAddress.Parse("1.1.1.1")), "no loopback or public address");
Check(!SetupPolicy.IsPrivate(IPAddress.Parse("172.32.0.1")), "public range boundary");
Check(SetupPolicy.IsPrivate(IPAddress.Parse("172.31.0.1")), "private range boundary");
