import { mount } from "svelte";
import "../../../../assets/brand/tokens.css";
import "../../../../assets/brand/system.css";
import "./app.css";
import App from "./App.svelte";

mount(App, { target: document.getElementById("app")! });
