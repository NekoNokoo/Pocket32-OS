namespace Pocket32.Studio;

internal static class Program
{
    [STAThread]
    private static void Main(string[] args)
    {
        ApplicationConfiguration.Initialize();
        if (args.Length == 2 && args[0] is "--setup" or "--updates")
        {
            using var lockPanel = new Mutex(true, @"Local\Pocket32.DesktopTools." + args[0], out var first);
            if (!first) {
                MessageBox.Show(Language.Text("Окно уже открыто. Переключитесь на него через Alt+Tab."), "Pocket32");
                return;
            }
            Application.Run(new DesktopTools(args[0], args[1]));
            return;
        }
        StudioEndpoint endpoint;
        try
        {
            endpoint = StudioEndpoint.Parse(args);
        }
        catch (ArgumentException error)
        {
            MessageBox.Show(error.Message, "Pocket Studio", MessageBoxButtons.OK, MessageBoxIcon.Error);
            return;
        }

        var instanceName = $@"Local\Pocket32.Studio.{endpoint.Port}";
        using var activate = new EventWaitHandle(false, EventResetMode.AutoReset, instanceName + ".Activate");
        using var instance = new Mutex(true, instanceName, out var firstInstance);
        if (!firstInstance)
        {
            activate.Set();
            return;
        }

        using var window = new StudioWindow(endpoint);
        _ = window.Handle;
        var wait = ThreadPool.RegisterWaitForSingleObject(activate, (_, _) => window.RequestActivation(),
            null, Timeout.Infinite, executeOnlyOnce: false);
        try
        {
            Application.Run(window);
        }
        finally
        {
            wait.Unregister(null);
            instance.ReleaseMutex();
        }
    }
}
