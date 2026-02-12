#!/usr/bin/env python3
"""
Analysis script to identify where most symbols are failing conditions in the SMC trading system.
Based on the terminal logs from service_c execution.
"""

import re
from collections import Counter, defaultdict
from typing import Dict, List, Tuple

def parse_log_data(log_content: str) -> Dict:
    """Parse the terminal log data to extract failure patterns."""
    
    # Regex patterns for different failure types
    patterns = {
        'choch_no_break_candles': r'CHOCH rejected: no break candles found.*symbol=(\w+)',
        'choch_no_structure_change': r'CHOCH rejected: no valid structure change.*symbol=(\w+)',
        'choch_ranged_structure': r'CHOCH rejected: ranged market structure.*symbol=(\w+)',
        'no_choch_confirmation': r'No CHOCH confirmation.*symbol=(\w+)',
        'no_patterns_found': r'No patterns found in any zone.*symbol=(\w+)',
        'ranged_structure_detected': r'⚪ RANGED STRUCTURE \(no clear HH/HL or LL/LH pattern\)',
        'bullish_structure_detected': r'✅ BULLISH STRUCTURE DETECTED! Protected HL=([\d.]+) @candle\[(\d+)\]',
        'bearish_structure_detected': r'✅ BEARISH STRUCTURE DETECTED! Protected LH=([\d.]+) @candle\[(\d+)\]',
        'insufficient_swings': r'❌ Insufficient swings for structure \(need 3\+ of each type\)',
        'scanned_candles': r'scanned_candles=(\d+)',
        'protected_swing_age': r'swing_formed_at=(\d+)'
    }
    
    results = {
        'symbol_failures': defaultdict(list),
        'failure_reasons': Counter(),
        'structure_types': Counter(),
        'scan_ranges': [],
        'swing_ages': [],
        'symbols_processed': set(),
        'detailed_failures': []
    }
    
    current_symbol = None
    lines = log_content.strip().split('\n')
    
    for line in lines:
        # Extract current symbol being processed
        if 'Checking zone' in line and 'symbol=' in line:
            match = re.search(r'symbol=(\w+)', line)
            if match:
                current_symbol = match.group(1)
                results['symbols_processed'].add(current_symbol)
        
        # Check for various failure patterns
        if 'CHOCH rejected: no break candles found' in line:
            match = re.search(patterns['choch_no_break_candles'], line)
            if match:
                symbol = match.group(1)
                results['symbol_failures'][symbol].append('no_break_candles')
                results['failure_reasons']['no_break_candles'] += 1
                results['detailed_failures'].append({'symbol': symbol, 'reason': 'no_break_candles', 'line': line})
                
                # Extract scanned candles count
                scan_match = re.search(patterns['scanned_candles'], line)
                if scan_match:
                    results['scan_ranges'].append(int(scan_match.group(1)))
        
        elif 'CHOCH rejected: no valid structure change' in line:
            match = re.search(patterns['choch_no_structure_change'], line)
            if match:
                symbol = match.group(1)
                results['symbol_failures'][symbol].append('no_valid_structure_change')
                results['failure_reasons']['no_valid_structure_change'] += 1
                results['detailed_failures'].append({'symbol': symbol, 'reason': 'no_valid_structure_change', 'line': line})
        
        elif 'CHOCH rejected: ranged market structure' in line:
            match = re.search(patterns['choch_ranged_structure'], line)
            if match:
                symbol = match.group(1)
                results['symbol_failures'][symbol].append('ranged_market_structure')
                results['failure_reasons']['ranged_market_structure'] += 1
                results['detailed_failures'].append({'symbol': symbol, 'reason': 'ranged_market_structure', 'line': line})
        
        elif 'No CHOCH confirmation' in line:
            match = re.search(patterns['no_choch_confirmation'], line)
            if match:
                symbol = match.group(1)
                results['symbol_failures'][symbol].append('no_choch_confirmation')
                results['failure_reasons']['no_choch_confirmation'] += 1
        
        elif 'No patterns found in any zone' in line:
            match = re.search(patterns['no_patterns_found'], line)
            if match:
                symbol = match.group(1)
                results['symbol_failures'][symbol].append('no_patterns_found')
                results['failure_reasons']['no_patterns_found'] += 1
        
        # Track structure types detected
        elif '✅ BULLISH STRUCTURE DETECTED' in line:
            results['structure_types']['bullish'] += 1
            # Extract swing age
            match = re.search(patterns['protected_swing_age'], line)
            if match:
                results['swing_ages'].append(int(match.group(1)))
        
        elif '✅ BEARISH STRUCTURE DETECTED' in line:
            results['structure_types']['bearish'] += 1
            # Extract swing age  
            match = re.search(patterns['protected_swing_age'], line)
            if match:
                results['swing_ages'].append(int(match.group(1)))
        
        elif '⚪ RANGED STRUCTURE' in line:
            results['structure_types']['ranged'] += 1
        
        elif '❌ Insufficient swings for structure' in line:
            results['failure_reasons']['insufficient_swings'] += 1
            if current_symbol:
                results['symbol_failures'][current_symbol].append('insufficient_swings')
    
    return results

def generate_analysis_report(results: Dict) -> str:
    """Generate a comprehensive analysis report."""
    
    total_symbols = len(results['symbols_processed'])
    
    report = f"""
🔍 SMC PATTERN DETECTION FAILURE ANALYSIS
==========================================

📊 OVERALL STATISTICS:
- Total symbols processed: {total_symbols}
- Total failure instances: {sum(results['failure_reasons'].values())}

🚫 TOP FAILURE REASONS (by frequency):
"""
    
    # Sort failure reasons by frequency
    for reason, count in results['failure_reasons'].most_common():
        percentage = (count / sum(results['failure_reasons'].values())) * 100
        report += f"  • {reason.replace('_', ' ').title()}: {count} ({percentage:.1f}%)\n"
    
    report += f"""
📈 MARKET STRUCTURE ANALYSIS:
  • Bullish structures detected: {results['structure_types']['bullish']}
  • Bearish structures detected: {results['structure_types']['bearish']} 
  • Ranged structures: {results['structure_types']['ranged']}
  • Insufficient swing data: {results['failure_reasons'].get('insufficient_swings', 0)}

🔍 CHOCH SCAN ANALYSIS:
"""
    
    if results['scan_ranges']:
        avg_scan = sum(results['scan_ranges']) / len(results['scan_ranges'])
        report += f"  • Average candles scanned per CHOCH attempt: {avg_scan:.1f}\n"
        report += f"  • Min/Max scan range: {min(results['scan_ranges'])}/{max(results['scan_ranges'])} candles\n"
    
    if results['swing_ages']:
        avg_age = sum(results['swing_ages']) / len(results['swing_ages'])
        report += f"  • Average protected swing age: {avg_age:.1f} candles\n"
        report += f"  • Min/Max swing age: {min(results['swing_ages'])}/{max(results['swing_ages'])} candles\n"
    
    report += f"""
💥 MOST PROBLEMATIC SYMBOLS:
"""
    
    # Find symbols with most failures
    symbol_failure_counts = {symbol: len(failures) for symbol, failures in results['symbol_failures'].items()}
    top_failing_symbols = sorted(symbol_failure_counts.items(), key=lambda x: x[1], reverse=True)[:10]
    
    for symbol, failure_count in top_failing_symbols:
        failure_types = Counter(results['symbol_failures'][symbol])
        failure_str = ", ".join([f"{reason}({count})" for reason, count in failure_types.most_common(3)])
        report += f"  • {symbol}: {failure_count} failures - {failure_str}\n"
    
    report += f"""
🔍 KEY INSIGHTS & RECOMMENDATIONS:
"""
    
    # Generate insights based on the data
    no_break_pct = (results['failure_reasons'].get('no_break_candles', 0) / sum(results['failure_reasons'].values())) * 100
    no_structure_pct = (results['failure_reasons'].get('no_valid_structure_change', 0) / sum(results['failure_reasons'].values())) * 100
    ranged_pct = (results['failure_reasons'].get('ranged_market_structure', 0) / sum(results['failure_reasons'].values())) * 100
    
    if no_break_pct > 30:
        report += f"  ⚠️  HIGH: {no_break_pct:.1f}% failures due to 'no break candles found'\n"
        report += "     → Market may be consolidating, consider adjusting CHOCH sensitivity\n"
    
    if no_structure_pct > 25:
        report += f"  ⚠️  HIGH: {no_structure_pct:.1f}% failures due to 'no valid structure change'\n"
        report += "     → HTF direction conflicts with LTF structure - review multi-timeframe logic\n"
    
    if ranged_pct > 20:
        report += f"  ⚠️  HIGH: {ranged_pct:.1f}% failures due to 'ranged market structure'\n"
        report += "     → Many symbols in consolidation - consider range-bound strategies\n"
    
    if results['structure_types']['ranged'] > results['structure_types']['bullish'] + results['structure_types']['bearish']:
        report += "  ⚠️  More ranged than trending structures detected\n"
        report += "     → Market environment may not be favorable for trend-following SMC\n"
    
    # Scan range analysis
    if results['scan_ranges'] and max(results['scan_ranges']) < 10:
        report += "  ⚠️  Very short CHOCH scan ranges (< 10 candles)\n"
        report += "     → Protected swings may be too recent, consider longer lookback\n"
    
    return report

def main():
    """Main analysis function."""
    
    # Read the terminal log data
    with open('/home/asifr/.cursor/projects/home-asifr-code-scalping-go-scalping/terminals/3.txt', 'r') as f:
        log_content = f.read()
    
    # Parse the data
    results = parse_log_data(log_content)
    
    # Generate and print the report
    report = generate_analysis_report(results)
    print(report)
    
    # Save detailed analysis to file
    with open('/home/asifr/code/scalping/go-scalping/failure_analysis_report.txt', 'w') as f:
        f.write(report)
        f.write("\n\n" + "="*50 + "\n")
        f.write("DETAILED FAILURE LOG:\n")
        f.write("="*50 + "\n")
        
        for failure in results['detailed_failures'][:20]:  # Top 20 detailed failures
            f.write(f"\n{failure['symbol']}: {failure['reason']}\n")
            f.write(f"  {failure['line']}\n")
    
    print(f"\n📄 Detailed report saved to: failure_analysis_report.txt")

if __name__ == "__main__":
    main()