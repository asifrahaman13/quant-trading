"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";

export default function Navigation() {
  const pathname = usePathname();

  const navItems = [
    {
      name: "Analytics",
      href: "/analytics",
      icon: "📊",
      description: "Performance & Balance",
    },
    {
      name: "Directions",
      href: "/directions",
      icon: "🧭",
      description: "Market Bias",
    },
    {
      name: "Liquidation",
      href: "/liquidation",
      icon: "🧊",
      description: "POI Zones",
    },
    {
      name: "Trades",
      href: "/trades",
      icon: "📋",
      description: "Trade History",
    },
    {
      name: "Signals",
      href: "/signals",
      icon: "📡",
      description: "Generated Signals",
    },
  ];

  return (
    <nav className="sticky top-0 z-40 border-b border-slate-800/50 bg-slate-900/80 backdrop-blur-xl">
      <div className="w-full px-6">
        <div className="flex h-16 items-center justify-between">
          {/* Logo/Brand */}
          <div className="flex items-center space-x-4">
            <Link href="/" className="group flex items-center space-x-3">
              <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-gradient-to-br from-blue-500 to-purple-600 shadow-lg shadow-blue-500/25 transition-shadow group-hover:shadow-blue-500/40">
                <span className="text-sm font-bold text-white">SM</span>
              </div>
              <div className="flex flex-col">
                <span className="bg-gradient-to-r from-blue-400 to-purple-400 bg-clip-text text-lg font-bold text-transparent">
                  Smart Money
                </span>
                <span className="text-xs text-slate-500">
                  Trading Dashboard
                </span>
              </div>
            </Link>
          </div>

          {/* Navigation Links */}
          <div className="flex items-center space-x-2">
            {navItems.map(item => {
              const isActive = pathname === item.href;
              return (
                <Link
                  key={item.name}
                  href={item.href}
                  className={`flex cursor-pointer items-center space-x-2 rounded-xl px-4 py-2.5 text-sm font-medium transition-all duration-200 ${
                    isActive
                      ? "border border-blue-500/30 bg-gradient-to-r from-blue-600/20 to-purple-600/20 text-blue-400 shadow-lg shadow-blue-500/10"
                      : "text-slate-400 hover:bg-slate-800/50 hover:text-slate-200"
                  }`}
                >
                  <span className="text-lg">{item.icon}</span>
                  <div className="flex flex-col">
                    <span>{item.name}</span>
                    <span
                      className={`text-xs ${isActive ? "text-blue-400/70" : "text-slate-500"}`}
                    >
                      {item.description}
                    </span>
                  </div>
                </Link>
              );
            })}
          </div>

          {/* Status Indicator */}
          <div className="flex items-center space-x-3">
            <div className="flex items-center space-x-2 rounded-full border border-emerald-500/20 bg-emerald-500/10 px-3 py-1.5">
              <div className="h-2 w-2 animate-pulse rounded-full bg-emerald-400 shadow-lg shadow-emerald-400/50"></div>
              <span className="text-sm font-medium text-emerald-400">Live</span>
            </div>
          </div>
        </div>
      </div>
    </nav>
  );
}
