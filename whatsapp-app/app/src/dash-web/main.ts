// The dashboards on their own, in a browser or the phone app. Same screens as the desktop app's tab.
import { mount } from "svelte";
import "../app.css";
import WebApp from "./WebApp.svelte";

mount(WebApp, { target: document.getElementById("app")! });
