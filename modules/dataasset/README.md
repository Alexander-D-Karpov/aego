# Typed data assets

Store reusable settings in records and tables. Other modules supply schemas for the values their tools and games need.

[`dataasset.New()`](module.go) registers as `data`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

The [registration code](module.go) installs record and table validators and finalizes the data types. [Validation](validate.go) reports invalid fields. [Data readers](../../data/) serve prepared records.

## Example

Create a NoiseProfile, derive a second profile and override only its seed. Change the parent frequency and check that both profiles inherit the change while their seeds stay different.

[Data guide](res/docs/data.md) · [Noise profiles](../noise/README.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/dataasset -run '^TestRecordDiagnostics$'
```

[All modules](../README.md)
