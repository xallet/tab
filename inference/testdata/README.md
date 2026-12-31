`v1` is an unmodified copy of `tests/fixtures/intelligence/inference/v1` in
webong/ext at `99b12b15573d3b877b873c31fb1b8fd5426a55f5`, and `../contract_gen.go`
is generated from it. To update, copy the files from one ext commit, change the
commit above, regenerate from the ext checkout and run `go test ./inference/...`:

```sh
python3 scripts/contractgen.py go tests/fixtures/intelligence/inference/v1 \
  --package inference --out <tab>/inference/contract_gen.go
```
