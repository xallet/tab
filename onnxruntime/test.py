#!/usr/bin/env python3
"""Checks a built guest: python3 test.py GUEST"""
import base64
import datetime
import hashlib
import json
import os
import struct
import subprocess
import sys
import tempfile


def varint(n):
    out = b""
    while True:
        n, low = n >> 7, n & 0x7F
        out += bytes([low | (0x80 if n else 0)])
        if not n:
            return out


def number(field, n):
    return varint(field << 3) + varint(n)


def field(number_, value):
    value = value.encode() if isinstance(value, str) else value
    return varint(number_ << 3 | 2) + varint(len(value)) + value


def model(operator, fixed=True):
    """An ONNX graph that applies one operator to a float32 tensor of shape [1, 2], or [1, N] if not fixed."""
    def value(name):
        shape = field(1, number(1, 1)) + field(1, number(1, 2) if fixed else field(2, "N"))
        return field(1, name) + field(2, field(1, number(1, 1) + field(2, shape)))
    node = field(1, "x") + field(2, "y") + field(4, operator)
    graph = field(1, node) + field(2, "test") + field(11, value("x")) + field(12, value("y"))
    return number(1, 8) + field(2, "test") + field(7, graph) + field(8, number(2, 13))


class Guest:
    def __init__(self, binary):
        self.process = subprocess.Popen([binary, "run"], stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        self.identity = self.send({"id": "hello", "operation": "session.hello"})["payload"]["identity"]

    def send(self, frame):
        deadline = datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(seconds=30)
        frame = {"apiVersion": "ext.io.pc/v1", "deadline": deadline.isoformat(), **frame}
        self.process.stdin.write(json.dumps(frame).encode() + b"\n")
        self.process.stdin.flush()
        return json.loads(self.process.stdout.readline())

    def infer(self, root, name, values, **options):
        """The output's values, or the error code."""
        tensor = {"shape": [1, 2], "format": "float32", "data": base64.b64encode(struct.pack("<2f", *values)).decode()}
        answer = self.send({
            "id": "1", "plugin": self.identity, "contract": {"name": "ext.intelligence.tensor", "version": "v1"},
            "operation": "infer", "surface": "action",
            "payload": {"apiVersion": "ext.io/v1", "kind": "request", "verb": "execute", "claim": "test",
                        "capability": "ext.intelligence.tensor/v1",
                        "data": {"root": root, "reference": f"onnxruntime/{name}@1", "inputs": [tensor], **options}}})
        if "error" in answer:
            return answer["error"]["code"]
        return struct.unpack("<2f", base64.b64decode(answer["payload"]["data"]["outputs"][0]["data"]))


def install(root, name, data, digest=None):
    folder = os.path.join(root, "onnxruntime", name, "1")
    os.makedirs(folder, exist_ok=True)
    with open(os.path.join(folder, "model.onnx"), "wb") as file:
        file.write(data)
    with open(os.path.join(folder, "manifest.json"), "w") as file:
        json.dump({"apiVersion": "content.model/v1", "provider": "onnxruntime", "name": name, "version": "1",
                   "artifacts": [{"role": "model", "file": "model.onnx",
                                  "sha256": digest or hashlib.sha256(data).hexdigest()}]}, file)
    return os.path.join(folder, "model.onnx")


def main():
    root = os.path.realpath(tempfile.mkdtemp(prefix="ext-onnx-test-"))
    guest = Guest(sys.argv[1])
    same, negative = model("Identity"), model("Neg")
    path = install(root, "first", same)
    install(root, "second", negative)
    assert guest.infer(root, "first", (2, 3)) == (2, 3)
    assert guest.infer(root, "first", (4, 5)) == (4, 5)
    assert guest.infer(root, "second", (2, 3)) == (-2, -3)
    assert guest.infer(root, "first", (2, 3)) == (2, 3)

    # A model whose shapes aren't fixed.
    install(root, "dynamic", model("Neg", fixed=False))
    assert guest.infer(root, "dynamic", (2, 3)) == (-2, -3)

    # A device the provider can't use is never replaced by the CPU. This build has Core ML's on macOS.
    assert guest.infer(root, "first", (2, 3), device="cpu") == (2, 3)
    for device in ("gpu", "neuralEngine"):
        expected = (2, 3) if sys.platform == "darwin" else "invalid_input"
        assert guest.infer(root, "first", (2, 3), device=device) == expected, device
    for device in ("npu", "abacus"):
        assert guest.infer(root, "first", (2, 3), device=device) == "invalid_input", device
    assert guest.infer(root, "first", (2, 3)) == (2, 3)

    # Other bytes under the same digest are refused, though the first model is loaded.
    with open(path, "wb") as file:
        file.write(negative)
    assert guest.infer(root, "first", (2, 3)) == "invalid_input"
    assert guest.infer(root, "first", (2, 3)) == "invalid_input"
    install(root, "first", negative)
    assert guest.infer(root, "first", (2, 3)) == (-2, -3)
    os.remove(path)
    assert guest.infer(root, "first", (2, 3)) in ("invalid_input", "native_failure")

    guest.process.stdin.close()
    assert guest.process.wait(10) == 0
    print("onnxruntime guest ok")


if __name__ == "__main__":
    main()
