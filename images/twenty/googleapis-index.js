"use strict";
// googleapis' index.js re-exports all ~340 generated clients; the server only uses gmail, calendar
// and people through `google`, plus the OAuth classes. Replaces build/src/index.js.
const { GoogleApis } = require("./googleapis");
exports.GoogleApis = GoogleApis;
exports.google = new GoogleApis();
exports.Common = require("googleapis-common");
exports.Auth = require("google-auth-library");
