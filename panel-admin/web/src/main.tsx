import React, { lazy, Suspense } from "react";
import { createRoot } from "react-dom/client";
import "./style.css";
const Admin = lazy(() => import("./App"));
const Public = lazy(() => import("./PublicApp"));
const admin =
  location.pathname === "/admin" || location.pathname.startsWith("/admin/");
createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <Suspense fallback={<div className="boot">正在加载…</div>}>
      {admin ? <Admin /> : <Public />}
    </Suspense>
  </React.StrictMode>,
);
