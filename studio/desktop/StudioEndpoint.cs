using System.Globalization;
using System.Net;

namespace Pocket32.Studio;

internal enum BridgeAvailability
{
    Ready,
    Unavailable,
    UnexpectedResponse,
}

internal sealed class StudioEndpoint(int port)
{
    public int Port { get; } = port;
    public Uri Studio { get; } = new($"http://127.0.0.1:{port}/studio");

    public static StudioEndpoint Parse(string[] args)
    {
        if (args.Length == 0)
            return new(47322);
        if (args is ["--port", var value] &&
            int.TryParse(value, NumberStyles.None, CultureInfo.InvariantCulture, out var port) &&
            port is > 0 and <= 65535)
            return new(port);
        throw new ArgumentException("Использование: Pocket32-Studio.exe [--port 1–65535]");
    }

    public bool AllowsNavigation(string destination) =>
        destination == Studio.AbsoluteUri ||
        destination == new Uri(Studio, "/simulator").AbsoluteUri;

    public static bool IsBridgePage(HttpResponseMessage response) =>
        response.StatusCode == HttpStatusCode.OK &&
        response.Headers.TryGetValues("X-Pocket32-UI", out var versions) &&
        versions.SequenceEqual(["1"]);

    public async Task<BridgeAvailability> WaitForBridgeAsync(CancellationToken cancellation)
    {
        using var http = new HttpClient(new HttpClientHandler { AllowAutoRedirect = false, UseProxy = false });
        using var deadline = CancellationTokenSource.CreateLinkedTokenSource(cancellation);
        deadline.CancelAfter(TimeSpan.FromSeconds(5));
        try
        {
            while (true)
            {
                try
                {
                    using var request = new HttpRequestMessage(HttpMethod.Head, Studio);
                    using var response = await http.SendAsync(request, deadline.Token);
                    return IsBridgePage(response) ? BridgeAvailability.Ready : BridgeAvailability.UnexpectedResponse;
                }
                catch (HttpRequestException)
                {
                    await Task.Delay(200, deadline.Token);
                }
            }
        }
        catch (OperationCanceledException) when (!cancellation.IsCancellationRequested)
        {
            return BridgeAvailability.Unavailable;
        }
    }
}
