# Practice app

These files hold planted weaknesses, so a check can be compared with a known answer.

- Every file ends in `.txt`. Nothing here can be started, and the server image does not contain this folder.
- `{{…}}` stands for a made-up key. The test fills it in while it runs, so no key is saved in this repository.
- `expected.json` lists the problems that must be found and the harmless look-alikes that must not be reported as proven.
- The practice web page and API are in `test/practice_app_test.go`. They run on your own computer during the test only.

Compare a check with the expected answer:

```bash
make practice-check
```
