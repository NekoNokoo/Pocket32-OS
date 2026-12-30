#!/usr/bin/env python3
"""Prepare Pocket32 LAN setup on microSD or configure the X4 Pro over USB."""

import argparse
import getpass
import hashlib
import ipaddress
import json
from pathlib import Path
import re
import ssl
import time
import warnings


def provision(port, payload):
    import serial

    wire = json.dumps(payload, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
    if len(wire) > 8192:
        raise ValueError("Settings exceed the firmware's USB input limit")
    wire += b"\n"
    with serial.Serial(baudrate=115200, timeout=0.3, write_timeout=2) as console:
        console.dtr = False
        console.rts = False
        console.port = port
        console.open()
        time.sleep(2)
        console.reset_input_buffer()
        for offset in range(0, len(wire), 128):
            console.write(wire[offset:offset + 128])
            console.flush()
            time.sleep(0.03)
        deadline = time.monotonic() + 8
        reply = bytearray()
        while time.monotonic() < deadline:
            reply.extend(console.read(128))
            while b"\n" in reply:
                line, _, reply = reply.partition(b"\n")
                message = line.strip()
                if message == b"Pocket32 LAN settings accepted":
                    return
                if message == b"Pocket32 LAN settings rejected":
                    raise ValueError("Firmware rejected the settings")
            if len(reply) > 512:
                reply.clear()
        raise TimeoutError("No USB acknowledgement from the firmware")


def certificates(path):
    pem = path.read_text(encoding="ascii")
    blocks = re.findall(r"-----BEGIN CERTIFICATE-----\s+[A-Za-z0-9+/=\r\n\t ]+-----END CERTIFICATE-----", pem)
    if not blocks:
        raise ValueError(f"No certificate found in {path}")
    return blocks


def bridge_trust(host, port, cert, ca):
    server = certificates(cert)
    chain = certificates(ca) if ca else server
    trust = "\n".join(chain) + "\n"
    pin = hashlib.sha256(ssl.PEM_cert_to_DER_cert(server[0])).hexdigest()
    if len(trust) >= 4096:
        raise ValueError("CA PEM must be under 4096 bytes")
    return {"host": str(host), "port": port, "ca": trust, "pin": pin}


def write_sd_setup(directory, trust):
    path = directory / "pocket32-setup.json"
    wire = (json.dumps({"v": 1, **trust}, separators=(",", ":")) + "\n").encode("utf-8")
    if len(wire) > 8192:
        raise ValueError("Settings exceed the firmware's microSD input limit")
    output = path.open("xb")
    try:
        with output:
            output.write(wire)
    except OSError:
        path.unlink(missing_ok=True)
        raise
    return path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("serial_port", nargs="?", help="USB serial port of the X4 Pro")
    parser.add_argument("--host", type=ipaddress.IPv4Address, help="IPv4 address from LAN_DEVICE_URL")
    parser.add_argument("--port", type=int, default=47323, help="TCP port from LAN_DEVICE_URL")
    parser.add_argument("--ssid", help="Wi-Fi network name")
    parser.add_argument("--cert", type=Path, help="Bridge PEM server certificate or certificate chain")
    parser.add_argument("--ca", type=Path, help="PEM issuing CA, defaults to the self-signed --cert")
    operation = parser.add_mutually_exclusive_group()
    operation.add_argument("--renew", action="store_true", help="replace only the pairing code")
    operation.add_argument("--sync-clock", action="store_true", help="set the hardware clock to this computer's UTC time")
    operation.add_argument("--write-sd", type=Path, metavar="FOLDER", help="write public Bridge setup to the root of a mounted microSD")
    args = parser.parse_args()
    if args.write_sd:
        if args.serial_port or not args.host or not args.cert or not 1 <= args.port <= 65535 or not 0 < args.host.packed[0] < 224:
            parser.error("--write-sd requires --host with a unicast IPv4 address, --cert and a valid TCP port")
    elif not args.serial_port:
        parser.error("provide a USB serial port or use --write-sd")
    elif not (args.renew or args.sync_clock) and (not args.host or not args.ssid or not args.cert or not 1 <= args.port <= 65535):
        parser.error("provide --host, --ssid, --cert and a valid TCP port, or use --renew or --sync-clock")

    try:
        if args.write_sd:
            path = write_sd_setup(args.write_sd, bridge_trust(args.host, args.port, args.cert, args.ca))
            print(f"Created {path}. Open Connections on X4 Pro to continue.")
            return
        if args.sync_clock:
            provision(args.serial_port, {"rtc_epoch": int(time.time())})
            print("X4 Pro hardware clock synchronized to UTC.")
            return
        warnings.simplefilter("error", getpass.GetPassWarning)
        payload = {}
        if not args.renew:
            if len(args.ssid.encode("utf-8")) > 32:
                raise ValueError("SSID must be at most 32 bytes")
            payload.update(bridge_trust(args.host, args.port, args.cert, args.ca))
            password = getpass.getpass("Wi-Fi password (empty for an open network): ")
            if len(password.encode("utf-8")) > 64:
                raise ValueError("Wi-Fi password must be at most 64 bytes")
            payload.update(ssid=args.ssid, password=password)
        code = getpass.getpass("LAN_DEVICE_CODE: ").strip().lower()
        if not re.fullmatch(r"[0-9a-f]{12}", code):
            raise ValueError("Pairing code must contain 12 hexadecimal digits")
        if not args.renew:
            payload["epoch"] = int(time.time())
        provision(args.serial_port, dict(payload, code=code))
    except (OSError, ValueError, ImportError, getpass.GetPassWarning) as error:
        parser.exit(1, f"{error}\n")
    print("Settings accepted by X4 Pro. Check the connection status on its screen.")


if __name__ == "__main__":
    main()
