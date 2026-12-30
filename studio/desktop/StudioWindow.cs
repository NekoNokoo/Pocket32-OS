using System.Diagnostics;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace Pocket32.Studio;

internal sealed class StudioWindow : Form
{
    private readonly StudioEndpoint endpoint;
    private readonly WebView2 view = new() { Dock = DockStyle.Fill, AllowExternalDrop = false };
    private readonly Label status = new() { AutoSize = true, MaximumSize = new Size(480, 0) };
    private readonly Button retry = new() { AutoSize = true, Text = Language.Text("Повторить"), Enabled = false };
    private readonly Button fallback = new() { AutoSize = true, Text = Language.Text("Открыть в браузере"), Visible = false };
    private readonly FlowLayoutPanel startup = new() {
        AutoSize = true,
        FlowDirection = FlowDirection.TopDown,
        WrapContents = false,
        Padding = new Padding(24),
    };
    private readonly CancellationTokenSource closing = new();
    private bool viewConfigured;

    public StudioWindow(StudioEndpoint endpoint)
    {
        this.endpoint = endpoint;
        Text = "Pocket Studio";
        StartPosition = FormStartPosition.CenterScreen;
        ClientSize = new Size(1280, 800);
        MinimumSize = new Size(720, 520);
        startup.Controls.AddRange([status, retry, fallback]);
        Controls.AddRange([view, startup]);
        startup.BringToFront();
        Shown += async (_, _) => await ConnectAsync();
        retry.Click += async (_, _) => await ConnectAsync();
        fallback.Click += (_, _) => OpenBrowser();
    }

    private async Task ConnectAsync()
    {
        retry.Enabled = false;
        fallback.Visible = false;
        status.Text = Language.Text("Подключение к Pocket32 Bridge…");
        try
        {
            var bridge = await endpoint.WaitForBridgeAsync(closing.Token);
            if (IsDisposed || closing.IsCancellationRequested)
                return;
            if (bridge != BridgeAvailability.Ready)
            {
                status.Text = bridge == BridgeAvailability.UnexpectedResponse
                    ? Language.Text("Неожиданный ответ на порту {0}. Проверьте порт и версию Pocket32 Bridge.", endpoint.Port)
                    : Language.Text("Pocket32 Bridge недоступен на порту {0}. Запустите Bridge и повторите подключение.", endpoint.Port);
                return;
            }

            status.Text = Language.Text("Запуск WebView2…");
            if (view.CoreWebView2 is null)
            {
                var data = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "Pocket32", "StudioWebView");
                var environment = await CoreWebView2Environment.CreateAsync(userDataFolder: data);
                if (IsDisposed || closing.IsCancellationRequested)
                    return;
                await view.EnsureCoreWebView2Async(environment);
                if (IsDisposed || closing.IsCancellationRequested)
                    return;
            }

            var core = view.CoreWebView2 ?? throw new InvalidOperationException("WebView2 initialization did not supply a view.");
            if (!viewConfigured)
                ConfigureView(core);
            await LoadStudioAsync(core);
        }
        catch (OperationCanceledException) when (closing.IsCancellationRequested) { }
        catch (WebView2RuntimeNotFoundException)
        {
            if (!IsDisposed)
            {
                status.Text = Language.Text("Microsoft Edge WebView2 Runtime не найден. Установите WebView2 или откройте Studio в браузере.");
                fallback.Visible = true;
            }
        }
        catch (Exception error) when (error is InvalidOperationException or System.Runtime.InteropServices.COMException or DllNotFoundException or IOException or UnauthorizedAccessException)
        {
            if (!IsDisposed)
            {
                status.Text = Language.Text("Не удалось открыть WebView2 (0x{0}). Повторите запуск или откройте Studio в браузере.", error.HResult.ToString("X8"));
                fallback.Visible = true;
            }
        }
        finally
        {
            if (!IsDisposed)
                retry.Enabled = true;
        }
    }

    private void ConfigureView(CoreWebView2 core)
    {
        core.Settings.AreHostObjectsAllowed = false;
        core.Settings.IsWebMessageEnabled = false;
        core.Settings.AreDevToolsEnabled = false;
        core.Settings.AreDefaultContextMenusEnabled = false;
        core.NavigationStarting += (_, args) => args.Cancel = !endpoint.AllowsNavigation(args.Uri);
        core.FrameNavigationStarting += (_, args) => args.Cancel = true;
        core.NewWindowRequested += (_, args) =>
        {
            args.Handled = true;
            if (args.IsUserInitiated && endpoint.AllowsNavigation(args.Uri))
                core.Navigate(args.Uri);
        };
        core.LaunchingExternalUriScheme += (_, args) => args.Cancel = true;
        core.PermissionRequested += (_, args) => args.State = CoreWebView2PermissionState.Deny;
        viewConfigured = true;
    }

    private async Task LoadStudioAsync(CoreWebView2 core)
    {
        status.Text = Language.Text("Загрузка Studio с порта {0}…", endpoint.Port);
        var completed = new TaskCompletionSource<CoreWebView2WebErrorStatus?>(TaskCreationOptions.RunContinuationsAsynchronously);
        ulong? navigation = null;
        void Started(object? _, CoreWebView2NavigationStartingEventArgs args)
        {
            if (!args.Cancel && args.Uri == endpoint.Studio.AbsoluteUri)
                navigation = args.NavigationId;
        }
        void Completed(object? _, CoreWebView2NavigationCompletedEventArgs args)
        {
            if (args.NavigationId == navigation)
                completed.TrySetResult(args.IsSuccess ? null : args.WebErrorStatus);
        }

        core.NavigationStarting += Started;
        core.NavigationCompleted += Completed;
        try
        {
            core.Navigate(endpoint.Studio.AbsoluteUri);
            var error = await completed.Task.WaitAsync(TimeSpan.FromSeconds(10), closing.Token);
            if (IsDisposed || closing.IsCancellationRequested)
                return;
            if (error is null)
            {
                startup.Visible = false;
                return;
            }
            status.Text = Language.Text("Не удалось загрузить Studio с порта {0} ({1}).", endpoint.Port, error);
            fallback.Visible = true;
        }
        catch (TimeoutException)
        {
            if (IsDisposed || closing.IsCancellationRequested)
                return;
            core.Stop();
            status.Text = Language.Text("Истекло время загрузки Studio с порта {0}.", endpoint.Port);
            fallback.Visible = true;
        }
        finally
        {
            core.NavigationStarting -= Started;
            core.NavigationCompleted -= Completed;
        }
    }

    public void RequestActivation()
    {
        try
        {
            BeginInvoke(() =>
            {
                if (WindowState == FormWindowState.Minimized)
                    WindowState = FormWindowState.Normal;
                Activate();
            });
        }
        catch (InvalidOperationException) when (IsDisposed || !IsHandleCreated) { }
    }

    private void OpenBrowser()
    {
        try
        {
            using var browser = Process.Start(new ProcessStartInfo(endpoint.Studio.AbsoluteUri) { UseShellExecute = true });
        }
        catch (System.ComponentModel.Win32Exception)
        {
            status.Text = Language.Text("Откройте {0} в браузере.", endpoint.Studio);
        }
    }

    protected override void OnFormClosed(FormClosedEventArgs args)
    {
        closing.Cancel();
        base.OnFormClosed(args);
    }
}
