# Pocket Relay

Pocket Relay принимает исходящее TLS-подключение Pocket Bridge и входящий с точки зрения VPS поток от X4 Pro. Для каждого компьютера задаётся отдельный IPv4-порт. На этом порту Relay передаёт байты TLS от устройства до Bridge. Сертификат Bridge и его закрытый ключ обслуживаются на компьютере, зашифрованные прикладные сообщения проходят через VPS. Локальный Studio продолжает работать на loopback.

## VPS

Подготовьте TLS-сертификат для DNS-имени Relay, например `relay.example.org`, и его ключ. Этот сертификат проверяет клиент Bridge при регистрации.

Для каждого компьютера создайте отдельный ключ маршрута. В примере файл хранится вне исходников. Вывод второй команды используется в поле `keySHA256`.

```sh
umask 077
openssl rand -hex 32 > desk.route
tr -d '\n\r' < desk.route | openssl dgst -sha256
```

Сохраните на VPS `relay.json` со следующей структурой. Подставьте выведенный SHA-256 в поле `keySHA256`. Файл `desk.route` передайте только на компьютер с Bridge.

```json
{
  "control": ":47400",
  "hosts": [
    {
      "id": "desk",
      "listen": ":47410",
      "keySHA256": "вставьте 64 шестнадцатеричных знака SHA-256"
    }
  ]
}
```

Соберите образ из корня проекта. Положите `relay.json`, `relay.pem` и `relay-key.pem` в каталог `/srv/pocket-relay`. Разрешите пользователю контейнера `65532:65532` чтение этих файлов.

```sh
docker build -f relay/Dockerfile -t pocket32-relay .
docker run -d --name pocket32-relay --restart unless-stopped --read-only --cap-drop=ALL \
  -p 47400:47400 -p 47410:47410 \
  --mount type=bind,source=/srv/pocket-relay,target=/config,readonly pocket32-relay \
  --config /config/relay.json --tls-cert /config/relay.pem --tls-key /config/relay-key.pem
```

Откройте TCP-порты Relay в правилах доступа VPS. Для следующего компьютера добавьте запись с отдельным ID, портом и SHA-256 собственного ключа и опубликуйте её порт в Docker. Конфигурация читается при запуске.

## Компьютер с Bridge

Подготовьте отдельный сертификат Bridge с публичным IPv4 Relay в SAN. Для сертификата собственного ЦС сохраните также PEM этого ЦС. Закрытый ключ Bridge остаётся на компьютере.

```powershell
.\Pocket32-Bridge-win64.exe --tray --open --device-listen 127.0.0.1:0 --device-tls-cert bridge.pem --device-tls-key bridge-key.pem --relay-control relay.example.org:47400 --relay-public 203.0.113.10:47410 --relay-host desk --relay-key-file desk.route
```

Замените `203.0.113.10` на публичный IPv4 своего VPS. Если сертификат управляющего входа Relay выдан своим ЦС, добавьте `--relay-ca relay-ca.pem`. Без этой опции Bridge использует системные доверенные корни. Разрешения для действий добавляются явно через `--device-allow-action` и учетные данные устройства выдаются в Studio либо в меню трея по обычным правилам.

## X4 Pro

Настройте `x4pro-wifi` по USB с публичным адресом и портом маршрута, сертификатом **Bridge** и свежим кодом устройства. Используйте `--ca`, если сертификат Bridge подписан собственным ЦС.

```sh
python3 firmware/provision-wifi.py /dev/cu.usbmodemXXXX \
  --host 203.0.113.10 --port 47410 --ssid 'Моя сеть' --cert bridge.pem
```

Relay передаёт активное соединение и освобождает его при разрыве. После восстановления маршрута X4 Pro переподключается по WSS и запрашивает состояние у Bridge. Для нескольких компьютеров добавьте отдельный маршрут на VPS и сохраните соответствующие настройки в разных слотах X4 Pro. Переключение между сохранёнными слотами требует только пароля выбранного слота. [Слоты на X4 Pro](../firmware/README.md#несколько-компьютеров).
