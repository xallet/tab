`v1` is an unmodified copy of `tests/fixtures/intelligence/tensor/v1` in
webong/ext at `77634a82d4e72f9ba242af7bb5a0654289fb5fb2`, and `../contract_gen.go`
is generated from it. To update, copy the files from one ext commit, change the
commit above, regenerate from the ext checkout and run `go test ./tensor/...`:

```sh
python3 scripts/contractgen.py go tests/fixtures/intelligence/tensor/v1 \
  --package tensor --out <tab>/tensor/contract_gen.go
```
