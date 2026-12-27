# Practice app

These files hold planted weaknesses, so a check can be compared with a known answer.

- Every file ends in `.txt`. Nothing here can be started, and the server image does not contain this folder.
- `{{…}}` stands for a made-up key. The test fills it in while it runs, so no key is saved in this repository.
- `expected.json` lists the problems that must be found and the harmless look-alikes that must not be reported as proven.
- The practice web page and API are in `test/practice_app_test.go`. They run on your own computer during the test only.

- `clean/` holds everyday safe code of each kind: Go, Python, a web page, a Node server, Java, PHP, Ruby, container and cloud settings, an AI feature and a build. Everything reported there is a false alarm. The test fails when 1 in 10 of all results, or more, are false alarms.

The first measurement was 4 false alarms in 38 results. Three were fixed in the rules, one is left: a list of `$1,$2` places that is built from a count. When you add a clean file, write it as people really write it, before you look at which rules it trips.

Compare a check with the expected answer:

```bash
make practice-check
```
