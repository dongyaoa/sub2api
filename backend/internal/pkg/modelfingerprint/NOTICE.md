# Dubias reference detector

Source [Ikaleio/dubias at cf93e0b8](https://github.com/Ikaleio/dubias/tree/cf93e0b8bc2d6268c2f9e950e2432a8e99c3409b), © 2026 xqy2006, distributed under the [MIT license](LICENSE).

The [public library](https://lm.ikale.io/#/library) built on 2026-12-22 contains 89 profiles drawn from 4,285 samples. `bank.json` keeps the metadata read by the official Go SDK. `shared_detector.bin.zst` is a losslessly compressed copy of the trained `data/shared_detector.bin`. The fixture in `../../service/testdata/dubias_sonnet_5_5.json` contains just the text and expected counts of the three accepted Claude Sonnet 5.5 group-1 replies in the upstream `holdout/samples.jsonl`.

## Updating the reference snapshot

From this directory, point Python 3.14 or later at a reviewed checkout of the upstream repository.

```sh
python import_bank.py /path/to/dubias
```

Check the library build date, model count and pooled model IDs against the upstream release. Update the attribution, aliases and expected values in `TestIntelligenceFingerprintOfflineDetector` as needed. Run `go test -tags unit ./internal/service -run TestIntelligenceFingerprint` from the backend directory before shipping both data files together. The service embeds them at build time and never fetches a newer library at runtime.

The SDK scores only the profiles in this snapshot. Its calibrated probabilities apply within that set. The application requires all three samples and an 80% top-candidate probability for an individual model verdict. The threshold is an application choice. See [Dubias methodology](https://lm.ikale.io/docs/principles) for the ranking method.
