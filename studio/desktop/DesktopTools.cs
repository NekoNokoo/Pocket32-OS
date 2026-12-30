using System.Diagnostics;
using System.Net.NetworkInformation;

namespace Pocket32.Studio;

internal sealed class DesktopTools : Form
{
    private readonly FlowLayoutPanel stack = new() {
        Dock = DockStyle.Fill, FlowDirection = FlowDirection.TopDown, WrapContents = false,
        AutoScroll = true, Padding = new Padding(26, 20, 20, 20)
    };
    private readonly Label result = new() { AutoSize = true, MaximumSize = new Size(480, 0), Margin = new Padding(3,14,3,6) };
    private readonly string profile;
    private bool busy;

    public DesktopTools(string panel, string profilePath)
    {
        profile = profilePath;
        Text = "Pocket32";
        Font = new Font("Segoe UI", 10);
        BackColor = Color.White;
        StartPosition = FormStartPosition.CenterScreen;
        AutoScaleMode = AutoScaleMode.Dpi;
        ClientSize = new Size(560, 570);
        MinimumSize = new Size(470, 450);
        MaximizeBox = false;
        Controls.Add(stack);
        if (panel == "--setup") Setup(); else Updates();
        stack.Controls.Add(result);
        FormClosing += (_, e) => { if (busy && e.CloseReason == CloseReason.UserClosing) e.Cancel = true; };
    }

    private static string T(string key, params object[] args) => Language.Text(key, args);
    private void Note(string label, bool title = false)
    {
        stack.Controls.Add(new Label {
            Text = label, AutoSize = true, MaximumSize = new Size(480, 0),
            Font = title ? new Font(Font.FontFamily, 17, FontStyle.Bold) : Font,
            Margin = new Padding(3, 10, 3, 6), UseMnemonic = false
        });
    }
    private Button ActionButton(string label, bool primary = false)
    {
        var b = new Button {
            AutoSize = true, Text = label, FlatStyle = FlatStyle.Flat,
            BackColor = primary ? Color.Black : Color.White, ForeColor = primary ? Color.White : Color.Black,
            Padding = new Padding(12, 4, 12, 4), Margin = new Padding(3, 9, 3, 0)
        };
        b.FlatAppearance.BorderColor = primary ? Color.Black : Color.LightGray;
        stack.Controls.Add(b);
        return b;
    }

    private static IEnumerable<DriveInfo> Cards()
    {
        foreach (var drive in DriveInfo.GetDrives())
        {
            bool usable;
            try { usable = drive.DriveType == DriveType.Removable && drive.IsReady; }
            catch (Exception) { continue; }
            if (usable) yield return drive;
        }
    }

    private void Setup()
    {
        Note(T("Подключить X4 Pro"), true);
        Note(T("Вставьте microSD в компьютер. Выберите адрес домашней сети, к которой подключите ридер."));
        var ips = new ComboBox { DropDownStyle = ComboBoxStyle.DropDownList, Width = 465, AccessibleName = T("Адрес компьютера") };
        var cards = new ComboBox { DropDownStyle = ComboBoxStyle.DropDownList, Width = 465, AccessibleName = "microSD" };
        Note(T("1. Адрес компьютера"));
        stack.Controls.Add(ips);
        Note(T("2. Съёмный диск"));
        stack.Controls.Add(cards);
        var refresh = ActionButton(T("Обновить список"));
        var apply = ActionButton(T("Подготовить карту и включить LAN"), true);
        var addresses = new List<string>();
        var drives = new List<string>();
        void Scan()
        {
            ips.Items.Clear();
            cards.Items.Clear();
            drives.Clear();
            addresses.Clear();
            apply.Enabled = false;
            try {
                foreach (var nic in NetworkInterface.GetAllNetworkInterfaces().Where(n =>
                    n.OperationalStatus == OperationalStatus.Up && n.NetworkInterfaceType != NetworkInterfaceType.Loopback)
                    .OrderByDescending(n => n.GetIPProperties().GatewayAddresses.Count > 0))
                foreach (var ip in nic.GetIPProperties().UnicastAddresses.Select(a => a.Address).Where(SetupPolicy.IsPrivate)) {
                    addresses.Add(ip.ToString());
                    ips.Items.Add($"{ip}   ·   {nic.Name}");
                }
                foreach (var d in Cards()) {
                    drives.Add(d.Name);
                    cards.Items.Add($"{d.Name}   {d.VolumeLabel}   ·   {d.TotalSize / 1073741824.0:0.#} GiB");
                }
                if (addresses.Count == 1) ips.SelectedIndex = 0;
                if (drives.Count == 1) cards.SelectedIndex = 0;
                apply.Enabled = addresses.Count > 0 && drives.Count > 0;
                result.Text = addresses.Count == 0 ? T("Подключитесь к домашней сети и обновите список.") :
                    drives.Count == 0 ? T("Вставьте карту в съёмный картридер и обновите список.") :
                    T("Будет создан только pocket32-setup.json. Проверьте букву диска.");
            } catch (Exception) { result.Text = T("Не удалось получить список. Проверьте карту и сеть."); }
        }
        refresh.Click += (_, _) => Scan();
        Shown += (_, _) => Scan();
        apply.Click += async (_, _) => {
            if (ips.SelectedIndex < 0 || cards.SelectedIndex < 0) {
                result.Text = T("Выберите адрес и карту."); return;
            }
            var root = drives[cards.SelectedIndex];
            var ip = addresses[ips.SelectedIndex];
            var target = Path.Combine(root, "pocket32-setup.json");
            if (File.Exists(target)) {
                result.Text = T("Файл настройки уже существует. Проверьте его перед повторной подготовкой.");
                return;
            }
            if (MessageBox.Show(this, T("Создать {0} и включить подключение ридера по адресу {1} после перезапуска?", target, ip),
                Text, MessageBoxButtons.YesNo, MessageBoxIcon.Question, MessageBoxDefaultButton.Button2) != DialogResult.Yes) return;
            await Run(async () => {
                if (!Cards().Any(d => d.Name == root)) throw new IOException();
                await Bridge("device-wizard", ip, root, profile);
                result.Text = T("Карта готова. Извлеките её безопасно. Завершите Bridge через трей и откройте Pocket32.exe. На ридере выберите «Подключения» → «Настройка с microSD». В Studio откройте «Устройства» → «Новый код».");
                apply.Enabled = false;
            }, T("Не удалось завершить настройку. Проверьте доступ к карте и наличие pocket32-setup.json."));
        };
    }

    private void Updates()
    {
        Note(T("Обновления Pocket32"), true);
        Note(T("Укажите папку выпуска или её HTTPS-адрес. Проверка выполняется при запуске. Подписанное обновление установится при следующем запуске Pocket32.exe."));
        Note(T("Источник обновлений"));
        var source = new TextBox { Width = 465, AccessibleName = T("Источник обновлений") };
        stack.Controls.Add(source);
        var folder = ActionButton(T("Выбрать папку"));
        var enable = ActionButton(T("Проверить и включить"), true);
        var disable = ActionButton(T("Отключить обновления"));
        var failure = T("Проверьте источник, подпись выпуска и доступ на запись в папку приложения.");
        Shown += async (_, _) => await Run(async () => {
            var state = (await Bridge("desktop-updates", "status")).Split('\n');
            source.Text = state.Length > 1 ? state[1].Trim() : "";
            result.Text = T("Сборка {0}", state[0].Trim()) + " · " +
                (source.Text.Length == 0 ? T("Автообновление выключено") : T("Автообновление включено"));
        }, failure);
        folder.Click += (_, _) => {
            using var picker = new FolderBrowserDialog();
            if (picker.ShowDialog(this) == DialogResult.OK) source.Text = picker.SelectedPath;
        };
        enable.Click += async (_, _) => {
            if (source.Text.Trim().Length == 0) { result.Text = T("Сначала выберите источник."); return; }
            await Run(async () => {
                var response = await Bridge("desktop-updates", "enable", source.Text.Trim());
                result.Text = response.Trim() == "pending" ? T("Обновление готово. Перезапустите Pocket32 через трей.") :
                    T("Установлена актуальная версия. Автообновление включено.");
            }, failure);
        };
        disable.Click += async (_, _) => await Run(async () => {
            await Bridge("desktop-updates", "disable");
            source.Clear();
            result.Text = T("Автообновление выключено");
        }, failure);
    }

    private async Task Run(Func<Task> action, string error)
    {
        if (busy) return;
        busy = true;
        stack.Enabled = false;
        UseWaitCursor = true;
        result.Text = T("Выполняется…");
        try { await action(); }
        catch (Exception) { result.Text = error; }
        finally { busy = false; stack.Enabled = true; UseWaitCursor = false; }
    }

    private static async Task<string> Bridge(params string[] args)
    {
        var exe = Path.Combine(AppContext.BaseDirectory, "Pocket32-Bridge-win64.exe");
        if (!File.Exists(exe)) exe = Path.Combine(AppContext.BaseDirectory, "Pocket32-Bridge.exe");
        var info = new ProcessStartInfo(exe) {
            UseShellExecute = false, CreateNoWindow = true, RedirectStandardOutput = true,
            StandardOutputEncoding = System.Text.Encoding.UTF8
        };
        foreach (var arg in args) info.ArgumentList.Add(arg);
        using var child = Process.Start(info) ?? throw new IOException();
        var output = await child.StandardOutput.ReadToEndAsync();
        await child.WaitForExitAsync();
        if (child.ExitCode != 0) throw new IOException();
        return output;
    }
}
