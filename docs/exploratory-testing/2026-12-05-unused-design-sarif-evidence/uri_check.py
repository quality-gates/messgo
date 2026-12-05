import json, sys, os
from urllib.parse import urlsplit, unquote
from jsonschema import FormatChecker
fc = FormatChecker()
print("uri-reference checker present:", "uri-reference" in fc.checkers)
doc = json.load(open(sys.argv[1]))
for r in doc["runs"][0]["results"]:
    u = r["locations"][0]["physicalLocation"]["artifactLocation"]["uri"]
    path = unquote(urlsplit(u).path)
    print(repr(u), "| valid uri-reference:", fc.conforms(u, "uri-reference"), "| decodes to:", repr(path), "| file exists:", os.path.isfile(os.path.join(sys.argv[2], path)))
